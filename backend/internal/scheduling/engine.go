package scheduling

import (
	"errors"
	"time"
)

// Event represents a busy calendar event.
type Event struct {
	Start        time.Time
	End          time.Time
	Transparency string // "opaque" (busy) or "transparent" (free)
}

// WorkingHours defines available time segments on a specific weekday in local timezone.
type WorkingHours struct {
	Weekday     time.Weekday
	StartMinute int // Minutes from midnight (e.g. 540 = 9:00 AM)
	EndMinute   int // Minutes from midnight (e.g. 1020 = 5:00 PM)
}

// SchedulingRules holds configurations for booking slots.
type SchedulingRules struct {
	BufferBefore  time.Duration
	BufferAfter   time.Duration
	MinimumNotice time.Duration
}

// TimeSlot represents a generated available meeting slot in UTC.
type TimeSlot struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// CalculateAvailability generates a list of free time slots for a single host.
func CalculateAvailability(
	hostWorkingHours []WorkingHours,
	busyEvents []Event,
	searchStart time.Time,
	searchEnd time.Time,
	hostLocation *time.Location,
	rules SchedulingRules,
	slotDuration time.Duration,
) ([]TimeSlot, error) {
	if searchStart.After(searchEnd) {
		return nil, errors.New("scheduling: searchStart must be before searchEnd")
	}
	if slotDuration <= 0 {
		return nil, errors.New("scheduling: slotDuration must be greater than zero")
	}

	now := time.Now().UTC()
	minNoticeTime := now.Add(rules.MinimumNotice)

	// 1. Prepare and expand busy event blocks with buffers in UTC
	type expandedBusy struct {
		start time.Time
		end   time.Time
	}
	expandedBusys := make([]expandedBusy, 0, len(busyEvents))
	for _, event := range busyEvents {
		if event.Transparency == "transparent" {
			continue
		}
		// Expand busy block by pre and post buffers
		eb := expandedBusy{
			start: event.Start.Add(-rules.BufferBefore),
			end:   event.End.Add(rules.BufferAfter),
		}
		expandedBusys = append(expandedBusys, eb)
	}

	var freeSlots []TimeSlot

	for slotStart := searchStart.UTC(); !slotStart.Add(slotDuration).After(searchEnd); slotStart = slotStart.Add(slotDuration) {
		slotEnd := slotStart.Add(slotDuration)

		// A. Check Minimum Notice Constraint
		if slotStart.Before(minNoticeTime) {
			continue
		}

		// B. Convert slot to host's local timezone to evaluate working hours
		localStart := slotStart.In(hostLocation)
		localEnd := slotEnd.In(hostLocation)

		// Check if local start and local end are on the same day for working hours evaluation
		// (if it crosses midnight, evaluate both parts or reject depending on policy. Here we match same-day weekday).
		weekday := localStart.Weekday()
		startMin := localStart.Hour()*60 + localStart.Minute()
		endMin := localEnd.Hour()*60 + localEnd.Minute()

		// Handle midnight wrapping for working hours check
		if localStart.Day() != localEnd.Day() {
			continue // Simplify to single-day slots for standard scheduling
		}

		// Verify working hours constraint
		inWorkingHours := false
		for _, wh := range hostWorkingHours {
			if wh.Weekday == weekday {
				if startMin >= wh.StartMinute && endMin <= wh.EndMinute {
					inWorkingHours = true
					break
				}
			}
		}
		if !inWorkingHours {
			continue
		}

		// C. Check overlaps with expanded busy blocks
		hasOverlap := false
		for _, eb := range expandedBusys {
			// Overlap condition: slotStart < eb.end AND slotEnd > eb.start
			if slotStart.Before(eb.end) && slotEnd.After(eb.start) {
				hasOverlap = true
				break
			}
		}

		if !hasOverlap {
			freeSlots = append(freeSlots, TimeSlot{
				Start: slotStart,
				End:   slotEnd,
			})
		}
	}

	return freeSlots, nil
}

// CalculateCollectiveAvailability calculates availability slots where ALL hosts are free.
func CalculateCollectiveAvailability(
	hostsWorkingHours [][]WorkingHours,
	hostsBusyEvents [][]Event,
	searchStart time.Time,
	searchEnd time.Time,
	locations []*time.Location,
	rules SchedulingRules,
	slotDuration time.Duration,
) ([]TimeSlot, error) {
	if len(hostsWorkingHours) == 0 {
		return nil, errors.New("scheduling: must provide at least one host")
	}
	if len(hostsWorkingHours) != len(hostsBusyEvents) || len(hostsWorkingHours) != len(locations) {
		return nil, errors.New("scheduling: size mismatch between hosts parameters")
	}

	// 1. Calculate free slots for Host 0
	collectiveSlots, err := CalculateAvailability(
		hostsWorkingHours[0],
		hostsBusyEvents[0],
		searchStart,
		searchEnd,
		locations[0],
		rules,
		slotDuration,
	)
	if err != nil {
		return nil, err
	}

	// 2. Intersect with remaining hosts
	for i := 1; i < len(hostsWorkingHours); i++ {
		hostSlots, err := CalculateAvailability(
			hostsWorkingHours[i],
			hostsBusyEvents[i],
			searchStart,
			searchEnd,
			locations[i],
			rules,
			slotDuration,
		)
		if err != nil {
			return nil, err
		}

		// Intersect collectiveSlots and hostSlots
		var intersected []TimeSlot
		for _, slotA := range collectiveSlots {
			for _, slotB := range hostSlots {
				if slotA.Start.Equal(slotB.Start) && slotA.End.Equal(slotB.End) {
					intersected = append(intersected, slotA)
					break
				}
			}
		}
		collectiveSlots = intersected
	}

	return collectiveSlots, nil
}
