package models

import (
	"errors"
	"fmt"
	"net/http"
	"time"
)

type dateComparison struct {
	adjust   DateAdjustment
	operator string
	expected time.Time
	zoned    bool
	now      bool
	format   string
}

// Go and Java format strings are different languages. Accept explicit supported
// Java layouts so an unknown pattern cannot silently produce different dates.
var actualDateLayouts = map[string]string{
	"yyyy-MM-dd": time.DateOnly, "dd/MM/yyyy": "02/01/2006", "MM/dd/yyyy": "01/02/2006",
	"yyyyMMdd": "20060102", "yyyy-MM-dd HH:mm:ss": time.DateTime,
	"yyyy-MM-dd'T'HH:mm:ss":        "2006-01-02T15:04:05",
	"yyyy-MM-dd'T'HH:mm:ssXXX":     time.RFC3339,
	"yyyy-MM-dd'T'HH:mm:ss.SSSXXX": "2006-01-02T15:04:05.000Z07:00",
}

func compileDate(before, after, equal *string, format string, adjust DateAdjustment) (*dateComparison, error) {
	var rule *dateComparison
	for _, entry := range []struct {
		op    string
		value *string
	}{{"before", before}, {"after", after}, {"equalToDateTime", equal}} {
		if entry.value == nil {
			continue
		}
		if rule != nil {
			return nil, errors.New("supply exactly one date matcher")
		}
		rule = &dateComparison{operator: entry.op, format: format}
		var err error
		if rule.adjust, rule.now, err = adjust.compile(*entry.value); err != nil {
			return nil, err
		}
		if !rule.now {
			rule.expected, rule.zoned, err = parseDate(*entry.value, "")
			if err != nil {
				return nil, fmt.Errorf("invalid %s date", entry.op)
			}
		}
	}
	if rule == nil && adjust != (DateAdjustment{}) {
		return nil, errors.New("date adjustments require a date matcher")
	}
	if format != "" {
		if rule == nil {
			return nil, errors.New("actualFormat requires a date matcher")
		}
		if _, ok := actualDateLayouts[format]; !ok {
			return nil, fmt.Errorf("unsupported date format %q", format)
		}
	}
	return rule, nil
}

func parseDate(value, format string) (time.Time, bool, error) {
	if format != "" {
		layout := actualDateLayouts[format]
		t, err := time.Parse(layout, value)
		return t, format == "yyyy-MM-dd'T'HH:mm:ssXXX" || format == "yyyy-MM-dd'T'HH:mm:ss.SSSXXX", err
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t, true, nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", time.DateOnly} {
		if t, err := time.Parse(layout, value); err == nil {
			return t, false, nil
		}
	}
	t, err := http.ParseTime(value)
	return t, true, err
}

func wallClock(t time.Time, zone *time.Location) time.Time {
	y, m, d := t.Date()
	h, min, s := t.Clock()
	return time.Date(y, m, d, h, min, s, t.Nanosecond(), zone)
}

func (m *dateComparison) matches(value string) bool {
	return m.matchesAt(value, time.Now())
}

func (m *dateComparison) matchesAt(value string, now time.Time) bool {
	actual, actualZoned, err := parseDate(value, m.format)
	if err != nil {
		return false
	}
	expected, zoned := m.expected, m.zoned
	if m.now {
		expected, zoned = now, true
	}
	expected = m.adjust.expectedDate(expected)
	actual = calendarBoundary(actual, m.adjust.TruncateActual)
	if !zoned {
		actual = wallClock(actual, time.UTC)
	} else if !actualZoned {
		actual = wallClock(actual, time.Local)
	}
	switch m.operator {
	case "before":
		return actual.Before(expected)
	case "after":
		return actual.After(expected)
	default:
		return actual.Equal(expected)
	}
}
