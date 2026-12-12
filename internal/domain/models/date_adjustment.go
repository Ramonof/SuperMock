package models

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type DateAdjustment struct {
	ExpectedOffset      *int   `json:"expectedOffset,omitempty"`
	ExpectedOffsetUnit  string `json:"expectedOffsetUnit,omitempty"`
	TruncateExpected    string `json:"truncateExpected,omitempty"`
	TruncateActual      string `json:"truncateActual,omitempty"`
	ApplyTruncationLast bool   `json:"applyTruncationLast,omitempty"`
}

var relativeDate = regexp.MustCompile(`^now\s*([+-])\s*([0-9]+)\s+([a-z]+)$`)

func (a DateAdjustment) compile(expression string) (DateAdjustment, bool, error) {
	now := expression == "now"
	if parts := relativeDate.FindStringSubmatch(expression); parts != nil {
		if a.ExpectedOffset != nil || a.ExpectedOffsetUnit != "" {
			return a, false, errors.New("supply the date offset only once")
		}
		n, err := strconv.Atoi(parts[1] + parts[2])
		if err != nil {
			return a, false, err
		}
		a.ExpectedOffset = &n
		a.ExpectedOffsetUnit = parts[3]
		now = true
	}
	if (a.ExpectedOffset != nil) != (a.ExpectedOffsetUnit != "") {
		return a, false, errors.New("expectedOffset and expectedOffsetUnit must be supplied together")
	}
	if a.ExpectedOffset != nil {
		if *a.ExpectedOffset < -1000000 || *a.ExpectedOffset > 1000000 {
			return a, false, errors.New("date offset exceeds one million units")
		}
		a.ExpectedOffsetUnit = strings.TrimSuffix(strings.ToLower(a.ExpectedOffsetUnit), "s")
		switch a.ExpectedOffsetUnit {
		case "millisecond", "second", "minute", "hour", "day", "week", "month", "year":
		default:
			return a, false, fmt.Errorf("unsupported offset unit %q", a.ExpectedOffsetUnit)
		}
	}
	for _, v := range []string{a.TruncateExpected, a.TruncateActual} {
		switch v {
		case "", "first minute of hour", "first hour of day", "first day of month", "first day of next month", "last day of month", "first day of year", "first day of next year", "last day of year":
		default:
			return a, false, fmt.Errorf("unsupported date truncation %q", v)
		}
	}
	return a, now, nil
}

func (a DateAdjustment) expectedDate(t time.Time) time.Time {
	if !a.ApplyTruncationLast {
		t = calendarBoundary(t, a.TruncateExpected)
	}
	if a.ExpectedOffset != nil {
		t = offsetDate(t, *a.ExpectedOffset, a.ExpectedOffsetUnit)
	}
	if a.ApplyTruncationLast {
		t = calendarBoundary(t, a.TruncateExpected)
	}
	return t
}

func offsetDate(t time.Time, n int, unit string) time.Time {
	switch unit {
	case "millisecond":
		return t.Add(time.Duration(n) * time.Millisecond)
	case "second":
		return t.Add(time.Duration(n) * time.Second)
	case "minute":
		return t.Add(time.Duration(n) * time.Minute)
	case "hour":
		return t.Add(time.Duration(n) * time.Hour)
	case "day":
		return t.AddDate(0, 0, n)
	case "week":
		return t.AddDate(0, 0, n*7)
	}
	// Match calendar arithmetic at month ends, including a leap-day anniversary.
	y, m, d := t.Date()
	if unit == "year" {
		y += n
	} else {
		m += time.Month(n)
	}
	lastDay := time.Date(y, m+1, 0, 0, 0, 0, 0, t.Location()).Day()
	return time.Date(y, m, min(d, lastDay), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
}

func calendarBoundary(t time.Time, boundary string) time.Time {
	y, m, d := t.Date()
	h := 0
	switch boundary {
	case "first minute of hour":
		h = t.Hour()
	case "first hour of day":
	case "first day of month":
		d = 1
	case "first day of next month":
		m++
		d = 1
	case "last day of month":
		m++
		d = 0
	case "first day of year":
		m, d = time.January, 1
	case "first day of next year":
		y++
		m, d = time.January, 1
	case "last day of year":
		m, d = time.December, 31
	default:
		return t
	}
	return time.Date(y, m, d, h, 0, 0, 0, t.Location())
}
