package scheduling

import (
	"testing"
	"time"
)

func TestCalculateAvailabilitySimple(t *testing.T) {
	location := time.UTC

	// Host works Mon 9:00 AM - 5:00 PM (540m to 1020m)
	workingHours := []WorkingHours{
		{Weekday: time.Monday, StartMinute: 540, EndMinute: 1020},
	}

	// Mock one busy event on Monday 11:00 AM - 12:00 PM (June 1, 2026 is a future Monday)
	searchStart := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC) // Monday 8am
	searchEnd := time.Date(2026, 6, 1, 15, 0, 0, 0, time.UTC)  // Monday 3pm

	busyEvents := []Event{
		{
			Start:        time.Date(2026, 6, 1, 11, 0, 0, 0, time.UTC),
			End:          time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
			Transparency: "opaque",
		},
	}

	rules := SchedulingRules{
		BufferBefore:  15 * time.Minute,
		BufferAfter:   15 * time.Minute,
		MinimumNotice: 0,
	}

	// Calculate availability slots of 1 hour (60m)
	slots, err := CalculateAvailability(workingHours, busyEvents, searchStart, searchEnd, location, rules, 1*time.Hour)
	if err != nil {
		t.Fatalf("Failed to calculate availability: %v", err)
	}

	// Expected slots (Host works 9:00 - 17:00 UTC)
	// Event is 11:00 - 12:00 UTC. Expanded with buffers = 10:45 - 12:15 UTC.
	// Potential hourly slots inside working hours:
	// - 09:00 - 10:00 (Free)
	// - 10:00 - 11:00 (Overlaps with 10:45 - 12:15, Busy)
	// - 11:00 - 12:00 (Overlaps with 10:45 - 12:15, Busy)
	// - 12:00 - 13:00 (Overlaps with 10:45 - 12:15, Busy)
	// - 13:00 - 14:00 (Free)
	// - 14:00 - 15:00 (Free)

	for _, slot := range slots {
		if slot.Start.Hour() >= 10 && slot.Start.Hour() <= 12 {
			t.Errorf("Slot %s - %s should be blocked by busy event & buffers", slot.Start, slot.End)
		}
	}
}

func TestCollectiveAvailability(t *testing.T) {
	location := time.UTC
	searchStart := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	searchEnd := time.Date(2026, 6, 1, 13, 0, 0, 0, time.UTC)

	// Host 1: works Mon 9-5, busy 10-11
	wh1 := []WorkingHours{{Weekday: time.Monday, StartMinute: 540, EndMinute: 1020}}
	busy1 := []Event{{Start: time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC), End: time.Date(2026, 6, 1, 11, 0, 0, 0, time.UTC), Transparency: "opaque"}}

	// Host 2: works Mon 9-5, busy 11-12
	wh2 := []WorkingHours{{Weekday: time.Monday, StartMinute: 540, EndMinute: 1020}}
	busy2 := []Event{{Start: time.Date(2026, 6, 1, 11, 0, 0, 0, time.UTC), End: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC), Transparency: "opaque"}}

	rules := SchedulingRules{
		BufferBefore:  0,
		BufferAfter:   0,
		MinimumNotice: 0,
	}

	slots, err := CalculateCollectiveAvailability(
		[][]WorkingHours{wh1, wh2},
		[][]Event{busy1, busy2},
		searchStart,
		searchEnd,
		[]*time.Location{location, location},
		rules,
		1*time.Hour,
	)
	if err != nil {
		t.Fatalf("Failed to calculate collective availability: %v", err)
	}

	// Search Window: 09:00 - 13:00 (4 hourly slots)
	// Host 1 busy: 10-11
	// Host 2 busy: 11-12
	// Expected Collective Free Slots (both hosts free):
	// - 09:00 - 10:00 (Free)
	// - 12:00 - 13:00 (Free)

	if len(slots) != 2 {
		t.Fatalf("Expected exactly 2 collective slots, got %d", len(slots))
	}

	if slots[0].Start.Hour() != 9 || slots[1].Start.Hour() != 12 {
		t.Errorf("Unexpected slots returned: %+v", slots)
	}
}
