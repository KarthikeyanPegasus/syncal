// Package canonical defines the provider-agnostic event representation used for
// hash-based idempotency and conflict detection in the cache-layer sync strategy.
//
// Only fields owned by CalSync are included. Provider-managed metadata (etag,
// changeKey, htmlLink, conferenceData, responseStatus, DTSTAMP, etc.) is
// intentionally excluded so that provider-side touches that don't change the
// logical event content do not produce false conflicts.
package canonical

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/spidey/syncal/internal/providers"
	"github.com/spidey/syncal/internal/timezone"
)

// Event holds the canonical, provider-neutral representation of a calendar event.
type Event struct {
	Title          string     `json:"title"`
	Description    string     `json:"description"`
	Location       string     `json:"location"`
	StartTime      time.Time  `json:"start_time"`
	EndTime        time.Time  `json:"end_time"`
	Timezone       string     `json:"timezone"` // IANA timezone name, normalized
	Status         string     `json:"status"`
	RecurrenceRule string     `json:"recurrence_rule"`
	IsAllDay       bool       `json:"is_all_day"`
	DateOnlyStart  string     `json:"date_only_start,omitempty"` // "2006-01-02" when is_all_day
	DateOnlyEnd    string     `json:"date_only_end,omitempty"`
	Visibility     string     `json:"visibility"`
	ConferenceURL  string     `json:"conference_url,omitempty"`
	Color          string     `json:"color,omitempty"`
	OrganizerEmail string     `json:"organizer_email,omitempty"`
	Attendees      []Attendee `json:"attendees"`
}

// Attendee holds only the identity and role of an event attendee.
// responseStatus is excluded — it changes without any user action (provider-managed).
type Attendee struct {
	Email string `json:"email"`
	Role  string `json:"role"` // "required" | "optional" | "organizer"
}

// Hash returns a stable hex-encoded SHA-256 over the canonical event.
// Attendees are sorted by email before hashing so the hash is order-independent.
// Times are normalized to UTC; all-day events use date-only strings.
func Hash(e Event) string {
	e.StartTime = e.StartTime.UTC().Truncate(time.Second)
	e.EndTime = e.EndTime.UTC().Truncate(time.Second)

	// Normalize IANA timezone name (translate Windows names)
	e.Timezone = timezone.ToIANA(e.Timezone)

	sort.Slice(e.Attendees, func(i, j int) bool {
		return e.Attendees[i].Email < e.Attendees[j].Email
	})

	b, _ := json.Marshal(e)
	sum := sha256.Sum256(b)
	return fmt.Sprintf("%x", sum)
}

// FromGoogleEvent converts a GoogleEvent to canonical form.
// Excluded: ETag, HTMLLink, HangoutLink, ConferenceData, Updated, Created,
// attendee ResponseStatus (all provider-managed).
func FromGoogleEvent(item providers.GoogleEvent) Event {
	isAllDay := item.Start.DateTime == "" && item.Start.Date != ""
	e := Event{
		Title:       item.Summary,
		Description: item.Description,
		Location:    item.Location,
		Status:      item.Status,
		Timezone:    item.Start.TimeZone,
		IsAllDay:    isAllDay,
		Visibility:  googleVisibility(item.Visibility),
		ConferenceURL: googleConferenceURL(item),
	}
	if e.Status == "" {
		e.Status = "confirmed"
	}

	if isAllDay {
		e.DateOnlyStart = item.Start.Date
		e.DateOnlyEnd = item.End.Date
	} else {
		e.StartTime = parseGoogleTime(item.Start.DateTime, item.Start.Date)
		e.EndTime = parseGoogleTime(item.End.DateTime, item.End.Date)
	}

	// Store only the RRULE line (first element); EXDATE is stored separately
	if len(item.Recurrence) > 0 {
		for _, r := range item.Recurrence {
			if strings.HasPrefix(r, "RRULE:") {
				e.RecurrenceRule = r
				break
			}
		}
	}

	for _, a := range item.Attendees {
		role := "required"
		if a.Organizer {
			role = "organizer"
			e.OrganizerEmail = strings.ToLower(a.Email)
		}
		e.Attendees = append(e.Attendees, Attendee{
			Email: strings.ToLower(a.Email),
			Role:  role,
		})
	}
	return e
}

// FromOutlookEvent converts an OutlookEvent to canonical form.
// Excluded: @odata.etag, changeKey, webLink, onlineMeeting, attendee Status.response.
func FromOutlookEvent(item providers.OutlookEvent) Event {
	// TZ-2 FIX: translate Windows timezone name to IANA
	tz := timezone.ToIANA(item.Start.TimeZone)
	isAllDay := isOutlookAllDay(item)

	e := Event{
		Title:       item.Subject,
		Description: item.Body.Content,
		Location:    item.Location.DisplayName,
		Timezone:    tz,
		Status:      "confirmed",
		IsAllDay:    isAllDay,
		Visibility:  outlookVisibility(item.Sensitivity),
	}
	if item.IsCancelled {
		e.Status = "cancelled"
	}

	if isAllDay {
		e.DateOnlyStart = item.Start.DateTime[:10]
		e.DateOnlyEnd = item.End.DateTime[:10]
	} else {
		e.StartTime = parseOutlookTime(item.Start.DateTime)
		e.EndTime = parseOutlookTime(item.End.DateTime)
	}

	for _, a := range item.Attendees {
		role := "required"
		if strings.EqualFold(a.Type, "optional") {
			role = "optional"
		}
		e.Attendees = append(e.Attendees, Attendee{
			Email: strings.ToLower(a.EmailAddress.Address),
			Role:  role,
		})
	}
	if item.Organizer.EmailAddress.Address != "" {
		e.OrganizerEmail = strings.ToLower(item.Organizer.EmailAddress.Address)
	}
	return e
}

// FromICalEvent converts a parsed ICalEvent to canonical form.
func FromICalEvent(item providers.ICalEvent) Event {
	status := item.Status
	if status == "" {
		status = "confirmed"
	}
	e := Event{
		Title:          item.Summary,
		Description:    item.Description,
		Location:       item.Location,
		StartTime:      item.Start.UTC(),
		EndTime:        item.End.UTC(),
		Status:         strings.ToLower(status),
		RecurrenceRule: item.RRule,
		IsAllDay:       item.IsAllDay,
		Visibility:     "default",
	}
	if item.IsAllDay {
		e.DateOnlyStart = item.Start.Format("2006-01-02")
		e.DateOnlyEnd = item.End.Format("2006-01-02")
	}
	return e
}

// OutboundAttendee carries the attendee fields available in an outbound payload.
type OutboundAttendee struct {
	Email string
	Role  string
}

// FromPayload builds a canonical event from the fields in an outbound event payload.
func FromPayload(
	title, description, location string,
	startTime, endTime time.Time,
	tz, status, rrule string,
	isAllDay bool,
	dateOnlyStart, dateOnlyEnd string,
	visibility, conferenceURL, color, organizerEmail string,
	attendees []OutboundAttendee,
) Event {
	if status == "" {
		status = "confirmed"
	}
	if visibility == "" {
		visibility = "default"
	}
	e := Event{
		Title:          title,
		Description:    description,
		Location:       location,
		StartTime:      startTime.UTC(),
		EndTime:        endTime.UTC(),
		Timezone:       timezone.ToIANA(tz),
		Status:         status,
		RecurrenceRule: rrule,
		IsAllDay:       isAllDay,
		DateOnlyStart:  dateOnlyStart,
		DateOnlyEnd:    dateOnlyEnd,
		Visibility:     visibility,
		ConferenceURL:  conferenceURL,
		Color:          color,
		OrganizerEmail: strings.ToLower(organizerEmail),
	}
	for _, a := range attendees {
		role := a.Role
		if role == "" {
			role = "required"
		}
		e.Attendees = append(e.Attendees, Attendee{
			Email: strings.ToLower(a.Email),
			Role:  role,
		})
	}
	return e
}

// ──────────────────────────────────────────────────────────────────────────────
// Provider-specific helpers
// ──────────────────────────────────────────────────────────────────────────────

func googleVisibility(v string) string {
	switch v {
	case "public":
		return "public"
	case "private":
		return "private"
	case "confidential":
		return "confidential"
	default:
		return "default"
	}
}

func googleConferenceURL(item providers.GoogleEvent) string {
	return item.HangoutLink
}

func outlookVisibility(s string) string {
	switch strings.ToLower(s) {
	case "private":
		return "private"
	case "confidential":
		return "confidential"
	case "personal":
		return "private"
	default:
		return "default"
	}
}

func isOutlookAllDay(item providers.OutlookEvent) bool {
	return item.IsAllDay
}

// ──────────────────────────────────────────────────────────────────────────────
// Time parsing helpers
// ──────────────────────────────────────────────────────────────────────────────

func parseGoogleTime(dateTime, date string) time.Time {
	if dateTime != "" {
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05"} {
			if t, err := time.Parse(layout, dateTime); err == nil {
				return t.UTC()
			}
		}
	}
	if date != "" {
		if t, err := time.Parse("2006-01-02", date); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func parseOutlookTime(s string) time.Time {
	for _, layout := range []string{
		"2006-01-02T15:04:05.0000000",
		"2006-01-02T15:04:05",
		time.RFC3339,
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
