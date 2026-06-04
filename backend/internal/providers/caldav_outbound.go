// Package providers — CalDAV outbound (create/update/delete) operations.
// CALDAV-1 FIX: implements PUT and DELETE so CalDAV accounts with
// sync_direction = "both" can push events to the server.
package providers

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// CalDAVEventInput contains the fields needed to write a CalDAV event.
type CalDAVEventInput struct {
	UID            string
	Summary        string
	Description    string
	Location       string
	StartTime      time.Time
	EndTime        time.Time
	IsAllDay       bool
	DateOnlyStart  string // "2006-01-02"
	DateOnlyEnd    string // "2006-01-02"
	RRule          string
	Exdate         string // newline-separated EXDATE lines
	Status         string // CONFIRMED|TENTATIVE|CANCELLED
	OrganizerEmail string
	Visibility     string // public|private|confidential|default
	ConferenceURL  string
	Color          string
	Attendees      []CalDAVAttendee
}

// CalDAVAttendee holds a single attendee for iCal ATTENDEE output.
type CalDAVAttendee struct {
	Email string
	Name  string
	Role  string // required|optional|organizer
}

// CreateCalendarObject creates a new event via HTTP PUT to the CalDAV server.
// hrefBase is the collection URL (e.g. "/calendars/user@example.com/default/").
// Returns the server-assigned ETag.
func (c *CalDAVClient) CreateCalendarObject(ctx context.Context, hrefBase string, event CalDAVEventInput) (string, error) {
	if event.UID == "" {
		return "", fmt.Errorf("caldav: create: UID is required")
	}
	href := hrefBase + event.UID + ".ics"
	icsData := renderICS(event)
	return c.putCalendarObject(ctx, href, icsData, "")
}

// UpdateCalendarObject updates an existing event via conditional PUT (If-Match ETag).
// If etag is empty the PUT is unconditional.
func (c *CalDAVClient) UpdateCalendarObject(ctx context.Context, href string, event CalDAVEventInput, etag string) (string, error) {
	icsData := renderICS(event)
	return c.putCalendarObject(ctx, href, icsData, etag)
}

// DeleteCalendarObject deletes an event by its href.
// If etag is non-empty the DELETE is conditional (safe for concurrent edits).
func (c *CalDAVClient) DeleteCalendarObject(ctx context.Context, href string, etag string) error {
	u := c.baseURL + href
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, nil)
	if err != nil {
		return fmt.Errorf("caldav: delete: failed to create request: %w", err)
	}
	req.SetBasicAuth(c.username, c.password)
	if etag != "" {
		req.Header.Set("If-Match", etag)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("caldav: delete: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil // already deleted — idempotent
	}
	if resp.StatusCode == http.StatusPreconditionFailed {
		return fmt.Errorf("caldav: delete: ETag mismatch — event was modified concurrently")
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("caldav: delete: API error [%d]: %s", resp.StatusCode, string(body))
	}
	return nil
}

// putCalendarObject sends a PUT request with an iCalendar body.
func (c *CalDAVClient) putCalendarObject(ctx context.Context, href, icsData, etag string) (string, error) {
	u := c.baseURL + href
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, strings.NewReader(icsData))
	if err != nil {
		return "", fmt.Errorf("caldav: put: failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "text/calendar; charset=utf-8")
	req.SetBasicAuth(c.username, c.password)
	if etag != "" {
		req.Header.Set("If-Match", etag)
	} else {
		req.Header.Set("If-None-Match", "*") // create-only: fail if already exists
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("caldav: put: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusPreconditionFailed {
		return "", fmt.Errorf("caldav: put: ETag mismatch or resource already exists [412]")
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("caldav: put: API error [%d]: %s", resp.StatusCode, string(body))
	}
	return resp.Header.Get("ETag"), nil
}

// renderICS generates a minimal but compliant iCalendar string for one VEVENT.
func renderICS(e CalDAVEventInput) string {
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\n")
	b.WriteString("VERSION:2.0\r\n")
	b.WriteString("PRODID:-//SynCal//SynCal//EN\r\n")
	b.WriteString("CALSCALE:GREGORIAN\r\n")
	b.WriteString("BEGIN:VEVENT\r\n")
	b.WriteString("UID:" + e.UID + "\r\n")
	b.WriteString("DTSTAMP:" + time.Now().UTC().Format("20060102T150405Z") + "\r\n")

	if e.IsAllDay && e.DateOnlyStart != "" {
		b.WriteString("DTSTART;VALUE=DATE:" + strings.ReplaceAll(e.DateOnlyStart, "-", "") + "\r\n")
		b.WriteString("DTEND;VALUE=DATE:" + strings.ReplaceAll(e.DateOnlyEnd, "-", "") + "\r\n")
	} else {
		b.WriteString("DTSTART:" + e.StartTime.UTC().Format("20060102T150405Z") + "\r\n")
		b.WriteString("DTEND:" + e.EndTime.UTC().Format("20060102T150405Z") + "\r\n")
	}

	if e.Summary != "" {
		b.WriteString("SUMMARY:" + foldICSLine(e.Summary) + "\r\n")
	}
	if e.Description != "" {
		b.WriteString("DESCRIPTION:" + foldICSLine(e.Description) + "\r\n")
	}
	if e.Location != "" {
		b.WriteString("LOCATION:" + foldICSLine(e.Location) + "\r\n")
	}
	if e.RRule != "" {
		// Ensure RRULE: prefix is present.
		rule := e.RRule
		if !strings.HasPrefix(rule, "RRULE:") {
			rule = "RRULE:" + rule
		}
		b.WriteString(rule + "\r\n")
	}
	// Write EXDATE lines as-is.
	if e.Exdate != "" {
		for _, line := range strings.Split(e.Exdate, "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				b.WriteString(line + "\r\n")
			}
		}
	}
	status := strings.ToUpper(e.Status)
	if status == "" {
		status = "CONFIRMED"
	}
	b.WriteString("STATUS:" + status + "\r\n")

	switch strings.ToLower(e.Visibility) {
	case "private":
		b.WriteString("CLASS:PRIVATE\r\n")
	case "confidential":
		b.WriteString("CLASS:CONFIDENTIAL\r\n")
	default:
		b.WriteString("CLASS:PUBLIC\r\n")
	}

	if e.OrganizerEmail != "" {
		b.WriteString("ORGANIZER;CN=" + e.OrganizerEmail + ":mailto:" + e.OrganizerEmail + "\r\n")
	}
	if e.ConferenceURL != "" {
		b.WriteString("X-GOOGLE-CONFERENCE:" + e.ConferenceURL + "\r\n")
	}
	if e.Color != "" {
		b.WriteString("X-APPLE-CALENDAR-COLOR:" + e.Color + "\r\n")
	}
	for _, a := range e.Attendees {
		role := "REQ-PARTICIPANT"
		if a.Role == "optional" {
			role = "OPT-PARTICIPANT"
		} else if a.Role == "organizer" {
			role = "CHAIR"
		}
		line := fmt.Sprintf("ATTENDEE;ROLE=%s;CN=%s:mailto:%s", role, a.Name, a.Email)
		b.WriteString(foldICSLine(line) + "\r\n")
	}

	b.WriteString("END:VEVENT\r\n")
	b.WriteString("END:VCALENDAR\r\n")
	return b.String()
}

// foldICSLine folds long iCal property values to 75-char lines per RFC 5545.
func foldICSLine(s string) string {
	// Escape special characters.
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, ";", "\\;")
	s = strings.ReplaceAll(s, ",", "\\,")
	s = strings.ReplaceAll(s, "\n", "\\n")

	if len(s) <= 72 {
		return s
	}
	var folded bytes.Buffer
	runes := []rune(s)
	for i := 0; i < len(runes); i += 72 {
		end := i + 72
		if end > len(runes) {
			end = len(runes)
		}
		if i > 0 {
			folded.WriteString("\r\n ")
		}
		folded.WriteString(string(runes[i:end]))
	}
	return folded.String()
}
