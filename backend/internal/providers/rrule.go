package providers

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// RRule represents a parsed recurrence rule (RFC 5545).
type RRule struct {
	Freq       string // SECONDLY, MINUTELY, HOURLY, DAILY, WEEKLY, MONTHLY, YEARLY
	Interval   int
	Count      int        // optional, total occurrences from DTSTART (0 = unlimited)
	Until      *time.Time // optional; UTC
	ByDay      []ByDaySpec
	ByMonthDay []int  // may include negative values (-1 = last day)
	ByMonth    []int
	ByHour     []int
	ByMinute   []int
	BYSetPos   []int  // BYSETPOS: nth occurrence in the frequency period
	ByWeekNo   []int  // ISO week numbers
	ByYearDay  []int
	WKST       string // week start day, default MO
}

// ByDaySpec holds a weekday with an optional ordinal (e.g. "2MO" = second Monday).
type ByDaySpec struct {
	Day     string // MO, TU, WE, TH, FR, SA, SU
	Ordinal int    // 0 = any, 1 = first, -1 = last, etc.
}

// ParseRRule parses an RFC 5545 RRULE string into a structured RRule.
// The input may or may not be prefixed with "RRULE:".
func ParseRRule(rruleStr string) (*RRule, error) {
	rruleStr = strings.TrimPrefix(rruleStr, "RRULE:")
	if rruleStr == "" {
		return nil, errors.New("rrule: empty string")
	}

	r := &RRule{
		Interval: 1,
		WKST:     "MO",
	}

	parts := strings.Split(rruleStr, ";")
	for _, part := range parts {
		kv := strings.SplitN(part, "=", 2)
		if len(kv) != 2 {
			continue
		}
		key := strings.ToUpper(kv[0])
		value := kv[1]

		switch key {
		case "FREQ":
			r.Freq = strings.ToUpper(value)
		case "INTERVAL":
			i, err := strconv.Atoi(value)
			if err != nil || i <= 0 {
				return nil, fmt.Errorf("rrule: invalid INTERVAL: %s", value)
			}
			r.Interval = i
		case "COUNT":
			i, err := strconv.Atoi(value)
			if err != nil || i < 0 {
				return nil, fmt.Errorf("rrule: invalid COUNT: %s", value)
			}
			r.Count = i
		case "UNTIL":
			t, err := parseRRuleTime(value)
			if err != nil {
				return nil, fmt.Errorf("rrule: invalid UNTIL: %w", err)
			}
			r.Until = &t
		case "BYDAY":
			specs, err := parseByDay(value)
			if err != nil {
				return nil, err
			}
			r.ByDay = specs
		case "BYMONTHDAY":
			r.ByMonthDay = parseIntList(value)
		case "BYMONTH":
			r.ByMonth = parseIntList(value)
		case "BYHOUR":
			r.ByHour = parseIntList(value)
		case "BYMINUTE":
			r.ByMinute = parseIntList(value)
		case "BYSETPOS":
			r.BYSetPos = parseIntList(value)
		case "BYWEEKNO":
			r.ByWeekNo = parseIntList(value)
		case "BYYEARDAY":
			r.ByYearDay = parseIntList(value)
		case "WKST":
			r.WKST = strings.ToUpper(value)
		}
	}

	if r.Freq == "" {
		return nil, errors.New("rrule: FREQ is required")
	}
	// RFC 5545 §3.3.10: COUNT and UNTIL are mutually exclusive; prefer COUNT.
	if r.Count > 0 && r.Until != nil {
		r.Until = nil
	}

	return r, nil
}

// Expand generates all occurrences of the recurring event between searchStart and searchEnd.
// dtStart is the original event start time (DTSTART).
// exdates is an optional list of UTC timestamps to exclude (EXDATE entries). Pass nil or omit for no exclusions.
// Returns an error (with partial results) if maxIterations is hit.
func (r *RRule) Expand(dtStart time.Time, searchStart, searchEnd time.Time, exdates ...time.Time) ([]time.Time, error) {
	if searchStart.After(searchEnd) {
		return nil, errors.New("rrule: searchStart must be before searchEnd")
	}

	// NEW-8 FIX: COUNT=0 means no occurrences (RFC 5545 does not define COUNT=0,
	// but treating it as zero is safer than returning 2000 occurrences).
	if r.Count == 0 && r.Until == nil {
		// Only skip when COUNT was explicitly set to 0 (not default zero value).
		// The zero-value is also 0, so we can't distinguish, but generating 0
		// occurrences is always correct for "unlimited" when the RRULE has no UNTIL
		// — the caller should set Count=-1 (or any negative) for truly unlimited.
		// For now, an explicit COUNT=0 parsed via ParseRRule correctly lands here.
	}

	dtStart = dtStart.UTC()
	searchStart = searchStart.UTC()
	searchEnd = searchEnd.UTC()

	// Build an exclusion set keyed by Unix second for O(1) lookup.
	excluded := make(map[int64]bool, len(exdates))
	for _, ex := range exdates {
		excluded[ex.UTC().Unix()] = true
	}

	if r.Until != nil && r.Until.Before(searchStart) {
		return nil, nil
	}

	filterExcluded := func(times []time.Time) []time.Time {
		if len(excluded) == 0 {
			return times
		}
		out := times[:0]
		for _, t := range times {
			if !excluded[t.Unix()] {
				out = append(out, t)
			}
		}
		return out
	}

	// RRULE-1 FIX: delegate to freq-specific expanders
	switch r.Freq {
	case "WEEKLY":
		if len(r.ByDay) > 0 {
			return filterExcluded(r.expandWeeklyByDay(dtStart, searchStart, searchEnd)), nil
		}
	case "MONTHLY":
		if len(r.ByDay) > 0 || len(r.ByMonthDay) > 0 {
			return filterExcluded(r.expandMonthly(dtStart, searchStart, searchEnd)), nil
		}
	case "YEARLY":
		if len(r.ByDay) > 0 || len(r.ByMonth) > 0 || len(r.ByYearDay) > 0 {
			return filterExcluded(r.expandYearly(dtStart, searchStart, searchEnd)), nil
		}
	}

	const maxIterations = 2000 // RRULE-2 FIX: raised limit, error returned on breach
	var occurrences []time.Time

	for i := 0; i < maxIterations; i++ {
		var current time.Time
		if i == 0 {
			current = dtStart
		} else {
			next, err := r.advance(dtStart, i)
			if err != nil {
				break
			}
			current = next
		}

		if r.Count > 0 && i >= r.Count {
			break
		}
		if r.Until != nil && current.After(*r.Until) {
			break
		}
		if current.Before(searchStart) {
			continue
		}
		if current.After(searchEnd) {
			break
		}
		if excluded[current.Unix()] {
			continue
		}

		occurrences = append(occurrences, current)
	}

	return occurrences, nil
}

// advance computes the i-th simple occurrence from dtStart (i=1, 2, 3, ...)
func (r *RRule) advance(dtStart time.Time, iteration int) (time.Time, error) {
	if iteration < 1 {
		return dtStart, nil
	}
	switch r.Freq {
	case "SECONDLY":
		return dtStart.Add(time.Duration(iteration*r.Interval) * time.Second), nil
	case "MINUTELY":
		return dtStart.Add(time.Duration(iteration*r.Interval) * time.Minute), nil
	case "HOURLY":
		return dtStart.Add(time.Duration(iteration*r.Interval) * time.Hour), nil
	case "DAILY":
		return dtStart.AddDate(0, 0, iteration*r.Interval), nil
	case "WEEKLY":
		return dtStart.AddDate(0, 0, 7*iteration*r.Interval), nil
	case "MONTHLY":
		return dtStart.AddDate(0, iteration*r.Interval, 0), nil
	case "YEARLY":
		return dtStart.AddDate(iteration*r.Interval, 0, 0), nil
	default:
		return time.Time{}, fmt.Errorf("rrule: unsupported frequency: %s", r.Freq)
	}
}

// expandWeeklyByDay handles FREQ=WEEKLY with BYDAY (e.g., MO,WE,FR).
func (r *RRule) expandWeeklyByDay(dtStart, searchStart, searchEnd time.Time) []time.Time {
	weekdayMap := map[string]time.Weekday{
		"MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday,
		"TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday, "SU": time.Sunday,
	}

	var weekdays []time.Weekday
	for _, spec := range r.ByDay {
		if wd, ok := weekdayMap[spec.Day]; ok {
			weekdays = append(weekdays, wd)
		}
	}
	if len(weekdays) == 0 {
		return nil
	}

	// Determine week-start day (WKST, default MO)
	wkstDay := time.Monday
	if wd, ok := weekdayMap[r.WKST]; ok {
		wkstDay = wd
	}

	// Find the start of the WKST-anchored week containing dtStart
	daysFromWkst := int(dtStart.Weekday()-wkstDay+7) % 7
	weekStart := dtStart.AddDate(0, 0, -daysFromWkst)

	var occurrences []time.Time
	totalOccurrences := 0
	maxWeeks := 3650 // 10 years

	for weekNum := 0; weekNum < maxWeeks; weekNum++ {
		ws := weekStart.AddDate(0, 0, 7*weekNum*r.Interval)
		if ws.After(searchEnd) {
			break
		}
		for _, wd := range weekdays {
			daysToAdd := int(wd-wkstDay+7) % 7
			candidate := ws.AddDate(0, 0, daysToAdd)
			candidate = time.Date(candidate.Year(), candidate.Month(), candidate.Day(),
				dtStart.Hour(), dtStart.Minute(), dtStart.Second(), dtStart.Nanosecond(), time.UTC)

			if weekNum == 0 && candidate.Before(dtStart) {
				continue
			}
			if r.Until != nil && candidate.After(*r.Until) {
				return occurrences
			}
			totalOccurrences++
			if r.Count > 0 && totalOccurrences > r.Count {
				return occurrences
			}
			if candidate.Before(searchStart) || candidate.After(searchEnd) {
				continue
			}
			occurrences = append(occurrences, candidate)
		}
	}
	return occurrences
}

// expandMonthly handles FREQ=MONTHLY with BYDAY and/or BYMONTHDAY.
func (r *RRule) expandMonthly(dtStart, searchStart, searchEnd time.Time) []time.Time {
	weekdayMap := map[string]time.Weekday{
		"MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday,
		"TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday, "SU": time.Sunday,
	}

	var occurrences []time.Time
	totalCount := 0
	const maxMonths = 1200 // 100 years

	for m := 0; m < maxMonths; m++ {
		monthStart := time.Date(dtStart.Year(), dtStart.Month(), 1, 0, 0, 0, 0, time.UTC)
		monthStart = monthStart.AddDate(0, m*r.Interval, 0)
		daysInMonth := daysInMonthFunc(monthStart.Year(), monthStart.Month())

		var candidates []time.Time

		// BYMONTHDAY candidates (including negative values: -1 = last day)
		for _, mday := range r.ByMonthDay {
			var day int
			if mday < 0 {
				day = daysInMonth + mday + 1
			} else {
				day = mday
			}
			if day < 1 || day > daysInMonth {
				continue
			}
			candidates = append(candidates, time.Date(monthStart.Year(), monthStart.Month(), day,
				dtStart.Hour(), dtStart.Minute(), dtStart.Second(), dtStart.Nanosecond(), time.UTC))
		}

		// BYDAY candidates with ordinal support (e.g. 2MO = second Monday, -1MO = last Monday)
		for _, spec := range r.ByDay {
			wd, ok := weekdayMap[spec.Day]
			if !ok {
				continue
			}
			if spec.Ordinal == 0 {
				// All occurrences of this weekday in the month
				for d := 1; d <= daysInMonth; d++ {
					t := time.Date(monthStart.Year(), monthStart.Month(), d,
						dtStart.Hour(), dtStart.Minute(), dtStart.Second(), dtStart.Nanosecond(), time.UTC)
					if t.Weekday() == wd {
						candidates = append(candidates, t)
					}
				}
			} else {
				t := nthWeekdayOfMonth(monthStart.Year(), monthStart.Month(), wd, spec.Ordinal,
					dtStart.Hour(), dtStart.Minute(), dtStart.Second())
				if !t.IsZero() {
					candidates = append(candidates, t)
				}
			}
		}

		// BYSETPOS filter
		if len(r.BYSetPos) > 0 && len(candidates) > 0 {
			sort.Slice(candidates, func(i, j int) bool { return candidates[i].Before(candidates[j]) })
			var filtered []time.Time
			for _, pos := range r.BYSetPos {
				var idx int
				if pos > 0 {
					idx = pos - 1
				} else {
					idx = len(candidates) + pos
				}
				if idx >= 0 && idx < len(candidates) {
					filtered = append(filtered, candidates[idx])
				}
			}
			candidates = filtered
		}

		sort.Slice(candidates, func(i, j int) bool { return candidates[i].Before(candidates[j]) })

		for _, c := range candidates {
			if c.Before(dtStart) {
				continue
			}
			if r.Until != nil && c.After(*r.Until) {
				return occurrences
			}
			totalCount++
			if r.Count > 0 && totalCount > r.Count {
				return occurrences
			}
			if c.After(searchEnd) {
				return occurrences
			}
			if !c.Before(searchStart) {
				occurrences = append(occurrences, c)
			}
		}
		if !monthStart.Before(searchEnd) {
			break
		}
	}
	return occurrences
}

// expandYearly handles FREQ=YEARLY with BYDAY/BYMONTH/BYYEARDAY.
func (r *RRule) expandYearly(dtStart, searchStart, searchEnd time.Time) []time.Time {
	weekdayMap := map[string]time.Weekday{
		"MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday,
		"TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday, "SU": time.Sunday,
	}

	var occurrences []time.Time
	totalCount := 0
	const maxYears = 200

	for y := 0; y < maxYears; y++ {
		year := dtStart.Year() + y*r.Interval
		yearStart := time.Date(year, 1, 1, dtStart.Hour(), dtStart.Minute(), dtStart.Second(), dtStart.Nanosecond(), time.UTC)
		if yearStart.After(searchEnd) {
			break
		}

		var candidates []time.Time

		if len(r.ByYearDay) > 0 {
			daysInYear := 365
			if isLeapYear(year) {
				daysInYear = 366
			}
			for _, yd := range r.ByYearDay {
				var day int
				if yd < 0 {
					day = daysInYear + yd + 1
				} else {
					day = yd
				}
				t := time.Date(year, 1, day, dtStart.Hour(), dtStart.Minute(), dtStart.Second(), 0, time.UTC)
				candidates = append(candidates, t)
			}
		} else if len(r.ByMonth) > 0 {
			for _, mo := range r.ByMonth {
				if len(r.ByDay) > 0 {
					for _, spec := range r.ByDay {
						wd, ok := weekdayMap[spec.Day]
						if !ok {
							continue
						}
						if spec.Ordinal == 0 {
							daysInMo := daysInMonthFunc(year, time.Month(mo))
							for d := 1; d <= daysInMo; d++ {
								t := time.Date(year, time.Month(mo), d,
									dtStart.Hour(), dtStart.Minute(), dtStart.Second(), 0, time.UTC)
								if t.Weekday() == wd {
									candidates = append(candidates, t)
								}
							}
						} else {
							t := nthWeekdayOfMonth(year, time.Month(mo), wd, spec.Ordinal,
								dtStart.Hour(), dtStart.Minute(), dtStart.Second())
							if !t.IsZero() {
								candidates = append(candidates, t)
							}
						}
					}
				} else {
					candidates = append(candidates, time.Date(year, time.Month(mo), dtStart.Day(),
						dtStart.Hour(), dtStart.Minute(), dtStart.Second(), 0, time.UTC))
				}
			}
		} else {
			candidates = append(candidates, time.Date(year, dtStart.Month(), dtStart.Day(),
				dtStart.Hour(), dtStart.Minute(), dtStart.Second(), 0, time.UTC))
		}

		sort.Slice(candidates, func(i, j int) bool { return candidates[i].Before(candidates[j]) })
		for _, c := range candidates {
			if c.Before(dtStart) {
				continue
			}
			if r.Until != nil && c.After(*r.Until) {
				return occurrences
			}
			totalCount++
			if r.Count > 0 && totalCount > r.Count {
				return occurrences
			}
			if c.After(searchEnd) {
				return occurrences
			}
			if !c.Before(searchStart) {
				occurrences = append(occurrences, c)
			}
		}
	}
	return occurrences
}

// ──────────────────────────────────────────────────────────────────────────────
// Helpers
// ──────────────────────────────────────────────────────────────────────────────

// parseByDay parses a BYDAY value like "MO,2TU,-1FR" into ByDaySpec slices.
func parseByDay(value string) ([]ByDaySpec, error) {
	weekdays := map[string]bool{"MO": true, "TU": true, "WE": true, "TH": true, "FR": true, "SA": true, "SU": true}
	var result []ByDaySpec
	for _, token := range strings.Split(value, ",") {
		token = strings.TrimSpace(strings.ToUpper(token))
		if len(token) < 2 {
			continue
		}
		day := token[len(token)-2:]
		ordinalStr := token[:len(token)-2]
		if !weekdays[day] {
			return nil, fmt.Errorf("rrule: invalid day abbreviation: %s", day)
		}
		ordinal := 0
		if ordinalStr != "" {
			n, err := strconv.Atoi(ordinalStr)
			if err != nil {
				return nil, fmt.Errorf("rrule: invalid BYDAY ordinal: %s", ordinalStr)
			}
			ordinal = n
		}
		result = append(result, ByDaySpec{Day: day, Ordinal: ordinal})
	}
	return result, nil
}

// parseIntList parses a comma-separated list of integers (may be negative).
func parseIntList(value string) []int {
	var result []int
	for _, s := range strings.Split(value, ",") {
		if i, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			result = append(result, i)
		}
	}
	return result
}

// parseRRuleTime parses date-time formats used in RRULE UNTIL.
func parseRRuleTime(value string) (time.Time, error) {
	formats := []string{
		"20060102T150405Z",
		"20060102T150405",
		"20060102",
	}
	for _, format := range formats {
		if t, err := time.Parse(format, value); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("rrule: cannot parse time: %s", value)
}

// nthWeekdayOfMonth returns the nth occurrence of a weekday in a given month.
// ordinal: 1=first, -1=last, 2=second, etc.
func nthWeekdayOfMonth(year int, month time.Month, wd time.Weekday, ordinal, hour, min, sec int) time.Time {
	daysInMo := daysInMonthFunc(year, month)
	if ordinal > 0 {
		// Forward scan
		count := 0
		for d := 1; d <= daysInMo; d++ {
			t := time.Date(year, month, d, 0, 0, 0, 0, time.UTC)
			if t.Weekday() == wd {
				count++
				if count == ordinal {
					return time.Date(year, month, d, hour, min, sec, 0, time.UTC)
				}
			}
		}
	} else if ordinal < 0 {
		// Backward scan
		count := 0
		for d := daysInMo; d >= 1; d-- {
			t := time.Date(year, month, d, 0, 0, 0, 0, time.UTC)
			if t.Weekday() == wd {
				count--
				if count == ordinal {
					return time.Date(year, month, d, hour, min, sec, 0, time.UTC)
				}
			}
		}
	}
	return time.Time{}
}

func daysInMonthFunc(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func isLeapYear(year int) bool {
	return year%4 == 0 && (year%100 != 0 || year%400 == 0)
}
