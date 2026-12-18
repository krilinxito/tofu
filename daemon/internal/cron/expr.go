// Package cron parses 5-field cron schedules and runs scheduled Tofu sessions.
package cron

import (
	"fmt"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

// Schedule is a parsed 5-field cron expression (minute, hour, day-of-month,
// month, day-of-week).
type Schedule struct {
	minute  uint64 // bits 0..59
	hour    uint32 // bits 0..23
	dom     uint32 // bits 1..31
	month   uint16 // bits 1..12
	dow     uint8  // bits 0..6 (Sunday = 0)
	domWild bool
	dowWild bool
	raw     string
}

var aliases = map[string]string{
	"@hourly": "0 * * * *",
	"@daily":  "0 0 * * *",
	"@weekly": "0 0 * * 0",
}

// Parse parses a standard 5-field cron expression or @hourly/@daily/@weekly
// alias, returning errs.BadRequest on any invalid syntax or out-of-range value.
func Parse(expr string) (Schedule, error) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return Schedule{}, fmt.Errorf("%w: cron schedule is empty", errs.BadRequest)
	}
	expanded := trimmed
	if strings.HasPrefix(trimmed, "@") {
		v, ok := aliases[strings.ToLower(trimmed)]
		if !ok {
			return Schedule{}, fmt.Errorf("%w: unknown cron alias %q (supported: @hourly, @daily, @weekly)", errs.BadRequest, trimmed)
		}
		expanded = v
	}
	fields := strings.Fields(expanded)
	if len(fields) != 5 {
		return Schedule{}, fmt.Errorf("%w: cron schedule must have 5 fields (minute hour day-of-month month day-of-week)", errs.BadRequest)
	}

	minMask, err := parseField(fields[0], "minute", 0, 59, 59, false)
	if err != nil {
		return Schedule{}, err
	}
	hourMask, err := parseField(fields[1], "hour", 0, 23, 23, false)
	if err != nil {
		return Schedule{}, err
	}
	domMask, err := parseField(fields[2], "day-of-month", 1, 31, 31, false)
	if err != nil {
		return Schedule{}, err
	}
	monthMask, err := parseField(fields[3], "month", 1, 12, 12, false)
	if err != nil {
		return Schedule{}, err
	}
	dowMask, err := parseField(fields[4], "day-of-week", 0, 6, 7, true)
	if err != nil {
		return Schedule{}, err
	}

	return Schedule{
		minute:  minMask,
		hour:    uint32(hourMask),
		dom:     uint32(domMask),
		month:   uint16(monthMask),
		dow:     uint8(dowMask),
		domWild: fields[2] == "*",
		dowWild: fields[4] == "*",
		raw:     trimmed,
	}, nil
}

// String returns the original trimmed cron expression.
func (s Schedule) String() string { return s.raw }

// Matches reports whether t falls on a minute matched by the schedule,
// evaluated in t's timezone.
func (s Schedule) Matches(t time.Time) bool {
	return s.matchMonth(t.Month()) &&
		s.matchDay(t.Day(), t.Weekday()) &&
		s.matchHour(t.Hour()) &&
		s.matchMinute(t.Minute())
}

// Next returns the earliest whole-minute time strictly after `after` that
// matches the schedule, in `after`'s timezone. If no time matches (e.g. Feb 31),
// it returns the zero time.
func (s Schedule) Next(after time.Time) time.Time {
	if s.minute == 0 || s.hour == 0 || s.dom == 0 || s.month == 0 || s.dow == 0 {
		return time.Time{}
	}
	loc := after.Location()
	// Advance strictly past `after` to the next whole-minute boundary (:00).
	t := after.Add(time.Minute - time.Duration(after.Second())*time.Second - time.Duration(after.Nanosecond()))
	limitYear := t.Year() + 8
	for t.Year() <= limitYear {
		if !s.matchMonth(t.Month()) {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc)
			continue
		}
		if !s.matchDay(t.Day(), t.Weekday()) {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
			continue
		}
		if !s.matchHour(t.Hour()) {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, loc)
			continue
		}
		if !s.matchMinute(t.Minute()) {
			t = t.Add(time.Minute)
			continue
		}
		return t
	}
	return time.Time{}
}

func (s Schedule) matchMinute(m int) bool     { return s.minute&(1<<uint(m)) != 0 }
func (s Schedule) matchHour(h int) bool       { return s.hour&(1<<uint(h)) != 0 }
func (s Schedule) matchMonth(m time.Month) bool { return s.month&(1<<uint(m)) != 0 }

// matchDay follows standard Vixie cron semantics: when both day-of-month and
// day-of-week are restricted (neither is "*"), either matching satisfies the day.
func (s Schedule) matchDay(day int, wd time.Weekday) bool {
	domOK := s.dom&(1<<uint(day)) != 0
	dowOK := s.dow&(1<<uint(wd)) != 0
	switch {
	case s.domWild && s.dowWild:
		return true
	case s.domWild:
		return dowOK
	case s.dowWild:
		return domOK
	default:
		return domOK || dowOK
	}
}

func parseField(field, name string, minVal, maxVal, parseMax int, foldSeven bool) (uint64, error) {
	var mask uint64
	for part := range strings.SplitSeq(field, ",") {
		if part == "" {
			return 0, fmt.Errorf("%w: empty item in cron %s field %q", errs.BadRequest, name, field)
		}
		base, stepStr, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			var err error
			step, err = parseUint(stepStr)
			if err != nil || step < 1 || step > maxVal {
				return 0, fmt.Errorf("%w: invalid step %q in cron %s field", errs.BadRequest, stepStr, name)
			}
		}

		var lo, hi int
		switch {
		case base == "*":
			lo, hi = minVal, maxVal
		case strings.Contains(base, "-"):
			loStr, hiStr, _ := strings.Cut(base, "-")
			var err error
			lo, err = parseUint(loStr)
			if err != nil {
				return 0, fmt.Errorf("%w: invalid range start %q in cron %s field", errs.BadRequest, loStr, name)
			}
			hi, err = parseUint(hiStr)
			if err != nil {
				return 0, fmt.Errorf("%w: invalid range end %q in cron %s field", errs.BadRequest, hiStr, name)
			}
			if lo < minVal || hi > parseMax || lo > hi {
				return 0, fmt.Errorf("%w: range %d-%d out of bounds (%d-%d) in cron %s field", errs.BadRequest, lo, hi, minVal, parseMax, name)
			}
		default:
			if hasStep {
				return 0, fmt.Errorf("%w: step requires * or a range in cron %s field (%q)", errs.BadRequest, name, part)
			}
			v, err := parseUint(base)
			if err != nil || v < minVal || v > parseMax {
				return 0, fmt.Errorf("%w: value %q out of bounds (%d-%d) in cron %s field", errs.BadRequest, base, minVal, parseMax, name)
			}
			lo, hi = v, v
		}

		for v := lo; v <= hi; v += step {
			bit := v
			if foldSeven && bit == 7 {
				bit = 0
			}
			mask |= 1 << uint(bit)
		}
	}
	if mask == 0 {
		return 0, fmt.Errorf("%w: cron %s field %q matches nothing", errs.BadRequest, name, field)
	}
	return mask, nil
}

// parseUint parses a strict ASCII non-negative integer (digits only, no signs).
func parseUint(s string) (int, error) {
	if s == "" || len(s) > 4 {
		return 0, fmt.Errorf("invalid integer %q", s)
	}
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("invalid integer %q", s)
		}
		n = n*10 + int(c-'0')
	}
	return n, nil
}
