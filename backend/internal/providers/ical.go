package providers

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ICalClient handles fetching and parsing iCalendar (.ics) subscription feeds.
type ICalClient struct {
	httpClient *HTTPClient
	feedURL    string
}

// NewICalClient creates a new iCal subscription client for the given feed URL.
func NewICalClient(feedURL string) *ICalClient {
	return &ICalClient{
		httpClient: NewHTTPClient(60 * time.Second),
		feedURL:    feedURL,
	}
}

// ICalFetchResult contains the result of fetching an iCal feed.
type ICalFetchResult struct {
	ETag         string
	LastModified string
	Body         string
	StatusCode   int
}

// ICalEvent represents a single VEVENT from an iCal feed after parsing.
type ICalEvent struct {
	UID         string
	Summary     string
	Description string
	Location    string
	Start       time.Time
	End         time.Time
	RRule       string
	Exdate      string // raw EXDATE lines, newline-separated (SYNC-1 FIX)
	Status      string
	IsAllDay    bool   // TZ-1 FIX: true when DTSTART;VALUE=DATE
	Color       string
}

// ICalFeedResult is the rich result from FetchFeed.
type ICalFeedResult struct {
	NotModified  bool
	ETag         string
	LastModified string
	Events       []ICalEvent
}

// FetchFeed fetches and parses the iCal feed, using conditional headers to avoid
// re-downloading unchanged content.
func (c *ICalClient) FetchFeed(ctx context.Context, etag, lastModified string) (*ICalFeedResult, error) {
	raw, err := c.FetchCalendar(ctx, c.feedURL, etag, lastModified)
	if err != nil {
		return nil, err
	}
	if raw.StatusCode == http.StatusNotModified {
		return &ICalFeedResult{NotModified: true}, nil
	}
	events, _ := c.ParseEvents(raw.Body)
	return &ICalFeedResult{
		ETag:         raw.ETag,
		LastModified: raw.LastModified,
		Events:       events,
	}, nil
}

// FetchCalendar fetches an iCal subscription URL, using conditional headers if available.
// Returns a 304 result if the content hasn't changed.
func (c *ICalClient) FetchCalendar(ctx context.Context, feedURL string, etag string, lastModified string) (*ICalFetchResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, fmt.Errorf("ical: failed to create request: %w", err)
	}

	// Send conditional headers
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	if lastModified != "" {
		req.Header.Set("If-Modified-Since", lastModified)
	}

	req.Header.Set("Accept", "text/calendar; charset=utf-8")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ical: fetch failed: %w", err)
	}
	defer resp.Body.Close()

	result := &ICalFetchResult{
		StatusCode:   resp.StatusCode,
		ETag:         resp.Header.Get("ETag"),
		LastModified: resp.Header.Get("Last-Modified"),
	}

	// 304 Not Modified - content unchanged
	if resp.StatusCode == http.StatusNotModified {
		return result, nil
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ical: unexpected status code: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("ical: failed to read body: %w", err)
	}

	result.Body = string(body)
	return result, nil
}

// ParseEvents parses VEVENT entries from an iCal (.ics) string.
// Returns a slice of parsed events and any parsing warnings.
func (c *ICalClient) ParseEvents(icalContent string) ([]ICalEvent, []error) {
	var events []ICalEvent
	var warnings []error

	scanner := bufio.NewScanner(strings.NewReader(icalContent))

	var currentEvent *ICalEvent
	var inEvent bool
	var descriptionLines []string

	for scanner.Scan() {
		line := scanner.Text()

		// Handle line folding (continuation lines start with space or tab)
		for strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			if len(descriptionLines) > 0 {
				descriptionLines[len(descriptionLines)-1] += strings.TrimSpace(line)
			}
			if !scanner.Scan() {
				break
			}
			line = scanner.Text()
		}

		if line == "BEGIN:VEVENT" {
			currentEvent = &ICalEvent{}
			inEvent = true
			descriptionLines = nil
			continue
		}

		if line == "END:VEVENT" && inEvent && currentEvent != nil {
			if currentEvent.UID != "" {
				currentEvent.Description = strings.Join(descriptionLines, "\n")
				events = append(events, *currentEvent)
			}
			currentEvent = nil
			inEvent = false
			continue
		}

		if !inEvent || currentEvent == nil {
			continue
		}

		colonIndex := strings.Index(line, ":")
		if colonIndex < 0 {
			continue
		}

		propName := line[:colonIndex]
		propValue := line[colonIndex+1:]

		// Handle parameters like VALUE=DATE
		propBase := propName
		if semiIndex := strings.Index(propName, ";"); semiIndex >= 0 {
			propBase = propName[:semiIndex]
		}

		switch propBase {
		case "UID":
			currentEvent.UID = propValue
		case "SUMMARY":
			currentEvent.Summary = propValue
		case "DESCRIPTION":
			descriptionLines = append(descriptionLines, propValue)
		case "LOCATION":
			currentEvent.Location = propValue
		case "DTSTART":
			// TZ-1 FIX: detect all-day events from VALUE=DATE or 8-char date string
			isDate := strings.Contains(propName, "VALUE=DATE") || len(propValue) == 8
			if isDate {
				currentEvent.IsAllDay = true
			}
			startTime, err := parseICalDateTime(propValue, propName)
			if err != nil {
				warnings = append(warnings, fmt.Errorf("ical: failed to parse DTSTART '%s': %w", propValue, err))
			} else {
				currentEvent.Start = startTime
			}
		case "DTEND":
			endTime, err := parseICalDateTime(propValue, propName)
			if err != nil {
				warnings = append(warnings, fmt.Errorf("ical: failed to parse DTEND '%s': %w", propValue, err))
			} else {
				currentEvent.End = endTime
			}
		case "RRULE":
			currentEvent.RRule = propValue
		case "EXDATE":
			// SYNC-1 FIX: store EXDATE lines for upstream processing
			if currentEvent.Exdate == "" {
				currentEvent.Exdate = "EXDATE:" + propValue
			} else {
				currentEvent.Exdate += "\nEXDATE:" + propValue
			}
		case "RDATE":
			if currentEvent.Exdate == "" {
				currentEvent.Exdate = "RDATE:" + propValue
			} else {
				currentEvent.Exdate += "\nRDATE:" + propValue
			}
		case "STATUS":
			currentEvent.Status = propValue
		case "X-STATUS":
			if currentEvent.Status == "" {
				currentEvent.Status = propValue
			}
		case "COLOR", "X-APPLE-CALENDAR-COLOR":
			currentEvent.Color = propValue
		}
	}

	return events, warnings
}

// DetermineRefreshInterval extracts the suggested REFRESH-INTERVAL from an iCal feed.
// Returns the minimum of the suggested interval and the safety threshold (1 hour default).
func DetermineRefreshInterval(icalContent string, defaultInterval time.Duration) time.Duration {
	scanner := bufio.NewScanner(strings.NewReader(icalContent))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "REFRESH-INTERVAL") {
			if idx := strings.Index(line, ":"); idx >= 0 {
				value := strings.TrimSpace(line[idx+1:])
				value = strings.TrimPrefix(value, "VALUE=DURATION:")
				value = strings.TrimPrefix(value, "PT")
				dur, err := time.ParseDuration(strings.ToLower(value))
				if err == nil && dur >= time.Hour {
					return dur
				}
			}
		}
	}
	return defaultInterval
}

// parseICalDateTime parses iCal datetime formats.
// Supports: "19970714T133000Z" (UTC), "19970714T133000" (local), "19970714" (date-only)
func parseICalDateTime(value string, propName string) (time.Time, error) {
	if strings.Contains(propName, ";VALUE=DATE") || len(value) == 8 {
		// Date-only format (YYYYMMDD)
		return time.Parse("20060102", value)
	}

	// DateTime format
	if strings.HasSuffix(value, "Z") {
		// UTC time
		return time.Parse("20060102T150405Z", value)
	}

	// Local time - treat as UTC for simplicity
	return time.Parse("20060102T150405", value)
}
