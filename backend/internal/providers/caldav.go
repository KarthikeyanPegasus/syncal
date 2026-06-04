package providers

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// CalDAVClient implements a CalDAV sync client.
type CalDAVClient struct {
	httpClient *HTTPClient
	baseURL    string
	username   string
	password   string
}

// NewCalDAVClient creates a new CalDAV client.
func NewCalDAVClient(baseURL, username, password string) *CalDAVClient {
	return &CalDAVClient{
		httpClient: NewHTTPClient(30 * time.Second),
		baseURL:    strings.TrimRight(baseURL, "/"),
		username:   username,
		password:   password,
	}
}

// CalDAVResource represents a changed resource returned by a sync-collection report.
type CalDAVResource struct {
	Href    string
	ETag    string
	ICS     string // iCalendar data (may be empty for deleted resources)
	Deleted bool
}

// CalDAVSyncResult is returned by SyncCollection.
type CalDAVSyncResult struct {
	Changed      []CalDAVResource
	NewSyncToken string
}

// CalDAV XML structs
type propfindResponse struct {
	XMLName   xml.Name               `xml:"multistatus"`
	Responses []propfindResponseItem `xml:"response"`
}

type propfindResponseItem struct {
	Href     string   `xml:"href"`
	Propstat propstat `xml:"propstat"`
}

type propstat struct {
	Status string `xml:"status"`
	Prop   prop   `xml:"prop"`
}

type prop struct {
	DisplayName     string `xml:"displayname,omitempty"`
	CalendarData    string `xml:"calendar-data,omitempty"`
	GetETag         string `xml:"getetag,omitempty"`
	SyncToken       string `xml:"sync-token,omitempty"`
	CalendarHomeSet string `xml:"calendar-home-set,omitempty"`
}

// SyncCollection performs a CalDAV sync-collection report.
// Returns a CalDAVSyncResult containing changed resources and a new sync token.
func (c *CalDAVClient) SyncCollection(ctx context.Context, calendarPath string, syncToken string) (*CalDAVSyncResult, error) {
	if !strings.HasPrefix(calendarPath, "/") {
		calendarPath = "/" + calendarPath
	}

	requestBody := c.buildSyncRequestBody(syncToken)

	req, err := http.NewRequestWithContext(ctx, "REPORT", c.baseURL+calendarPath, strings.NewReader(requestBody))
	if err != nil {
		return nil, fmt.Errorf("caldav: failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	req.Header.Set("Depth", "1")
	req.SetBasicAuth(c.username, c.password)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("caldav: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("caldav: sync token expired (%d)", resp.StatusCode)
	}

	if resp.StatusCode != http.StatusMultiStatus {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("caldav: API error [%d]: %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("caldav: failed to read response: %w", err)
	}

	return c.parseSyncResponse(body)
}

// GetCalendarObject fetches a single calendar object (VCALENDAR) by its href.
func (c *CalDAVClient) GetCalendarObject(ctx context.Context, href string) (string, string, error) {
	u := c.baseURL + href
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", "", fmt.Errorf("caldav: failed to create get request: %w", err)
	}
	req.Header.Set("Accept", "text/calendar")
	req.SetBasicAuth(c.username, c.password)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("caldav: get request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("caldav: get error [%d]", resp.StatusCode)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", fmt.Errorf("caldav: failed to read event data: %w", err)
	}

	return string(data), resp.Header.Get("ETag"), nil
}

// DiscoverCalendarHomeSet discovers the user's calendar home set URL.
func (c *CalDAVClient) DiscoverCalendarHomeSet(ctx context.Context, userPrincipalPath string) (string, error) {
	body := `<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:" xmlns:cal="urn:ietf:params:xml:ns:caldav">
	<d:prop>
		<cal:calendar-home-set />
	</d:prop>
</d:propfind>`

	req, err := http.NewRequestWithContext(ctx, "PROPFIND", c.baseURL+userPrincipalPath, strings.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("caldav: failed to create propfind request: %w", err)
	}
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	req.Header.Set("Depth", "0")
	req.SetBasicAuth(c.username, c.password)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("caldav: propfind request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusMultiStatus {
		return "", fmt.Errorf("caldav: propfind error [%d]", resp.StatusCode)
	}

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("caldav: failed to read propfind response: %w", err)
	}

	var result propfindResponse
	if err := xml.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("caldav: failed to parse propfind response: %w", err)
	}

	for _, item := range result.Responses {
		if item.Propstat.Prop.CalendarHomeSet != "" {
			return item.Propstat.Prop.CalendarHomeSet, nil
		}
	}

	return "", fmt.Errorf("caldav: calendar-home-set not found")
}

// ListCalendars lists available calendars for the user.
func (c *CalDAVClient) ListCalendars(ctx context.Context, calendarHomeSet string) ([]string, error) {
	body := `<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:" xmlns:cal="urn:ietf:params:xml:ns:caldav">
	<d:prop>
		<d:displayname />
		<cal:calendar-data />
	</d:prop>
</d:propfind>`

	req, err := http.NewRequestWithContext(ctx, "PROPFIND", c.baseURL+calendarHomeSet, strings.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("caldav: failed to create calendar list request: %w", err)
	}
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	req.Header.Set("Depth", "1")
	req.SetBasicAuth(c.username, c.password)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("caldav: calendar list request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusMultiStatus {
		return nil, fmt.Errorf("caldav: calendar list error [%d]", resp.StatusCode)
	}

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("caldav: failed to read calendar list response: %w", err)
	}

	var result propfindResponse
	if err := xml.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("caldav: failed to parse calendar list response: %w", err)
	}

	var calendars []string
	for _, item := range result.Responses {
		if strings.Contains(item.Propstat.Status, "200") {
			calendars = append(calendars, item.Href)
		}
	}

	return calendars, nil
}

// ParseICSEvent parses the first VEVENT from an ICS string and returns an ICalEvent.
func ParseICSEvent(ics string) *ICalEvent {
	client := &ICalClient{httpClient: NewHTTPClient(10 * time.Second)}
	events, _ := client.ParseEvents(ics)
	if len(events) > 0 {
		return &events[0]
	}
	return nil
}

func (c *CalDAVClient) buildSyncRequestBody(syncToken string) string {
	if syncToken == "" {
		return `<?xml version="1.0" encoding="utf-8"?>
<d:sync-collection xmlns:d="DAV:" xmlns:cal="urn:ietf:params:xml:ns:caldav">
	<d:sync-level>1</d:sync-level>
	<d:prop>
		<d:getetag />
		<cal:calendar-data />
	</d:prop>
</d:sync-collection>`
	}

	var buf bytes.Buffer
	xml.EscapeText(&buf, []byte(syncToken))
	escapedToken := buf.String()

	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<d:sync-collection xmlns:d="DAV:" xmlns:cal="urn:ietf:params:xml:ns:caldav">
	<d:sync-token>%s</d:sync-token>
	<d:sync-level>1</d:sync-level>
	<d:prop>
		<d:getetag />
		<cal:calendar-data />
	</d:prop>
</d:sync-collection>`, escapedToken)
}

func (c *CalDAVClient) parseSyncResponse(body []byte) (*CalDAVSyncResult, error) {
	var result propfindResponse
	if err := xml.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("caldav: failed to parse sync response: %w", err)
	}

	syncResult := &CalDAVSyncResult{}

	for _, item := range result.Responses {
		if item.Propstat.Prop.SyncToken != "" {
			syncResult.NewSyncToken = item.Propstat.Prop.SyncToken
			continue
		}

		resource := CalDAVResource{Href: item.Href}

		if strings.Contains(item.Propstat.Status, "404") {
			resource.Deleted = true
		} else {
			resource.ETag = item.Propstat.Prop.GetETag
			resource.ICS = item.Propstat.Prop.CalendarData
		}

		syncResult.Changed = append(syncResult.Changed, resource)
	}

	return syncResult, nil
}
