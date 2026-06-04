package providers

import (
	"testing"
	"time"
)

func TestParseRRule_Daily(t *testing.T) {
	r, err := ParseRRule("FREQ=DAILY;INTERVAL=2;COUNT=5")
	if err != nil {
		t.Fatalf("Failed to parse RRULE: %v", err)
	}

	if r.Freq != "DAILY" {
		t.Fatalf("Expected FREQ=DAILY, got %s", r.Freq)
	}
	if r.Interval != 2 {
		t.Fatalf("Expected INTERVAL=2, got %d", r.Interval)
	}
	if r.Count != 5 {
		t.Fatalf("Expected COUNT=5, got %d", r.Count)
	}
}

func TestParseRRule_Weekly(t *testing.T) {
	r, err := ParseRRule("FREQ=WEEKLY;BYDAY=MO,WE,FR;INTERVAL=1")
	if err != nil {
		t.Fatalf("Failed to parse RRULE: %v", err)
	}

	if r.Freq != "WEEKLY" {
		t.Fatalf("Expected FREQ=WEEKLY, got %s", r.Freq)
	}
	if len(r.ByDay) != 3 {
		t.Fatalf("Expected 3 BYDAY values, got %d", len(r.ByDay))
	}
}

func TestParseRRule_Until(t *testing.T) {
	r, err := ParseRRule("FREQ=DAILY;UNTIL=20260601T120000Z")
	if err != nil {
		t.Fatalf("Failed to parse RRULE: %v", err)
	}

	if r.Until == nil {
		t.Fatal("Expected UNTIL to be parsed")
	}
	if !r.Until.Equal(time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("Expected UNTIL=2026-06-01T12:00:00Z, got %s", r.Until.Format(time.RFC3339))
	}
}

func TestExpand_Daily(t *testing.T) {
	r, err := ParseRRule("FREQ=DAILY;COUNT=5")
	if err != nil {
		t.Fatalf("Failed to parse RRULE: %v", err)
	}

	dtStart := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	searchStart := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	searchEnd := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)

	occurrences, err := r.Expand(dtStart, searchStart, searchEnd)
	if err != nil {
		t.Fatalf("Failed to expand RRULE: %v", err)
	}

	if len(occurrences) != 5 {
		t.Fatalf("Expected 5 occurrences, got %d", len(occurrences))
	}

	// Verify dates: June 1, 2, 3, 4, 5
	expectedDays := []int{1, 2, 3, 4, 5}
	for i, occ := range occurrences {
		if occ.Day() != expectedDays[i] {
			t.Errorf("Occurrence %d: expected day %d, got %d", i, expectedDays[i], occ.Day())
		}
	}
}

func TestExpand_WeeklyWithByDay(t *testing.T) {
	r, err := ParseRRule("FREQ=WEEKLY;BYDAY=MO,WE,FR;COUNT=6")
	if err != nil {
		t.Fatalf("Failed to parse RRULE: %v", err)
	}

	dtStart := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC) // Monday
	searchStart := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	searchEnd := time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC)

	occurrences, err := r.Expand(dtStart, searchStart, searchEnd)
	if err != nil {
		t.Fatalf("Failed to expand RRULE: %v", err)
	}

	// Should have exactly 6 occurrences: Mon 6/1, Wed 6/3, Fri 6/5, Mon 6/8, Wed 6/10, Fri 6/12
	if len(occurrences) != 6 {
		t.Fatalf("Expected 6 occurrences (2 weeks of MWF), got %d", len(occurrences))
	}

	expectedDays := []int{1, 3, 5, 8, 10, 12}
	for i, occ := range occurrences {
		if occ.Day() != expectedDays[i] {
			t.Errorf("Occurrence %d: expected day %d, got %d", i, expectedDays[i], occ.Day())
		}
	}

	// Verify they are all Mon, Wed, or Fri
	validWeekdays := map[time.Weekday]bool{
		time.Monday: true, time.Wednesday: true, time.Friday: true,
	}
	for _, occ := range occurrences {
		if !validWeekdays[occ.Weekday()] {
			t.Errorf("Expected Mon/Wed/Fri only, got %s", occ.Weekday())
		}
	}
}

func TestExpand_OutsideRange(t *testing.T) {
	r, err := ParseRRule("FREQ=DAILY;COUNT=10")
	if err != nil {
		t.Fatalf("Failed to parse RRULE: %v", err)
	}

	dtStart := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	// Search range that starts after all events
	searchStart := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	searchEnd := time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC)

	occurrences, err := r.Expand(dtStart, searchStart, searchEnd)
	if err != nil {
		t.Fatalf("Failed to expand RRULE: %v", err)
	}

	if len(occurrences) != 0 {
		t.Fatalf("Expected 0 occurrences outside search range, got %d", len(occurrences))
	}
}

func TestParseRRule_Empty(t *testing.T) {
	_, err := ParseRRule("")
	if err == nil {
		t.Fatal("Expected error for empty RRULE string")
	}
}

func TestParseRRule_NoFreq(t *testing.T) {
	_, err := ParseRRule("INTERVAL=2;COUNT=5")
	if err == nil {
		t.Fatal("Expected error for RRULE without FREQ")
	}
}

func TestExpand_Monthly(t *testing.T) {
	r, err := ParseRRule("FREQ=MONTHLY;INTERVAL=1;COUNT=3")
	if err != nil {
		t.Fatalf("Failed to parse RRULE: %v", err)
	}

	dtStart := time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)
	searchStart := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	searchEnd := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)

	occurrences, err := r.Expand(dtStart, searchStart, searchEnd)
	if err != nil {
		t.Fatalf("Failed to expand monthly RRULE: %v", err)
	}

	if len(occurrences) != 3 {
		t.Fatalf("Expected 3 monthly occurrences, got %d", len(occurrences))
	}

	expectedMonths := []time.Month{time.January, time.February, time.March}
	for i, occ := range occurrences {
		if occ.Month() != expectedMonths[i] {
			t.Errorf("Occurrence %d: expected month %s, got %s", i, expectedMonths[i], occ.Month())
		}
	}
}

func TestRRule_WeeklyInterval(t *testing.T) {
	r, err := ParseRRule("FREQ=WEEKLY;INTERVAL=2;COUNT=4")
	if err != nil {
		t.Fatalf("Failed to parse RRULE: %v", err)
	}

	dtStart := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC) // Monday
	searchStart := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	searchEnd := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)

	occurrences, err := r.Expand(dtStart, searchStart, searchEnd)
	if err != nil {
		t.Fatalf("Failed to expand bi-weekly RRULE: %v", err)
	}

	if len(occurrences) != 4 {
		t.Fatalf("Expected 4 bi-weekly occurrences, got %d", len(occurrences))
	}

	// Every 2 weeks from June 1: June 1, June 15, June 29, July 13
	expectedDays := []int{1, 15, 29, 13}
	for i, occ := range occurrences {
		if occ.Day() != expectedDays[i] {
			t.Errorf("Occurrence %d: expected day %d, got %d", i, expectedDays[i], occ.Day())
		}
	}
}
