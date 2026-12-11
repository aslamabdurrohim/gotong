// Package schedule parses simple, human-friendly routine schedules:
//
//	every 30m          every 2h          every 1h30m
//	daily 08:00        weekdays 08:00    weekends 10:00
//	mon,wed,fri 09:30  sun 20:00
//	once 2026-12-12 09:00   (one time only)
//
// Times are in the computer's local time zone.
package schedule

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// MinInterval keeps "every" schedules from running too often.
const MinInterval = 5 * time.Minute

// Schedule says when a routine runs.
type Schedule struct {
	every  time.Duration  // >0 for "every ..." schedules
	hour   int            // for day schedules
	minute int            //
	days   [7]bool        // indexed by time.Weekday
	once   time.Time      // for "once ..." schedules
	source string         //
	loc    *time.Location //
}

var dayNames = map[string]time.Weekday{
	"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday,
	"thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday,
}

// Parse reads a schedule. Examples are in the package comment.
func Parse(s string) (Schedule, error) {
	src := strings.Join(strings.Fields(strings.ToLower(s)), " ")
	sch := Schedule{source: src, loc: time.Local}
	parts := strings.Fields(src)
	if len(parts) == 3 && parts[0] == "once" {
		at, err := time.ParseInLocation("2006-01-02 15:04", parts[1]+" "+parts[2], sch.loc)
		if err != nil {
			return sch, fmt.Errorf("%q is not a date and time like 2026-12-12 09:00", parts[1]+" "+parts[2])
		}
		sch.once = at
		return sch, nil
	}
	if len(parts) != 2 {
		return sch, errors.New(`use "every 30m", "daily 08:00", "weekdays 08:00", "mon,wed,fri 09:30" or "once 2026-12-12 09:00"`)
	}
	if parts[0] == "every" {
		d, err := time.ParseDuration(parts[1])
		if err != nil {
			return sch, fmt.Errorf("%q is not a duration like 30m or 2h", parts[1])
		}
		if d < MinInterval {
			return sch, fmt.Errorf("the shortest interval is %s", MinInterval)
		}
		sch.every = d
		return sch, nil
	}

	switch parts[0] {
	case "daily", "everyday":
		for i := range sch.days {
			sch.days[i] = true
		}
	case "weekdays":
		for d := time.Monday; d <= time.Friday; d++ {
			sch.days[d] = true
		}
	case "weekends":
		sch.days[time.Saturday], sch.days[time.Sunday] = true, true
	default:
		for _, name := range strings.Split(parts[0], ",") {
			d, ok := dayNames[strings.TrimSpace(name)[:min(3, len(strings.TrimSpace(name)))]]
			if !ok {
				return sch, fmt.Errorf("unknown day %q (use mon, tue, wed, thu, fri, sat, sun)", name)
			}
			sch.days[d] = true
		}
	}
	t, err := time.Parse("15:04", parts[1])
	if err != nil {
		return sch, fmt.Errorf("%q is not a time like 08:00", parts[1])
	}
	sch.hour, sch.minute = t.Hour(), t.Minute()
	return sch, nil
}

// String returns the normalised schedule text.
func (s Schedule) String() string { return s.source }

// Once reports whether the schedule runs one time only.
func (s Schedule) Once() bool { return !s.once.IsZero() }

// Next returns the first run time strictly after t (zero for a one-time
// schedule whose time has passed).
func (s Schedule) Next(t time.Time) time.Time {
	if s.Once() {
		if s.once.After(t) {
			return s.once
		}
		return time.Time{}
	}
	if s.every > 0 {
		return t.Add(s.every)
	}
	loc := s.loc
	if loc == nil {
		loc = time.Local
	}
	t = t.In(loc)
	for i := 0; i <= 7; i++ {
		day := t.AddDate(0, 0, i)
		at := time.Date(day.Year(), day.Month(), day.Day(), s.hour, s.minute, 0, 0, loc)
		if at.After(t) && s.days[at.Weekday()] {
			return at
		}
	}
	return t.AddDate(0, 0, 7) // unreachable with at least one day set
}
