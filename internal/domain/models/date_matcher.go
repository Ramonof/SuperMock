package models

import (
	"errors"
	"fmt"
	"time"

	"SuperStub/internal/domain/models/datelocale"
)

type dateComparison struct {
	adjust   DateAdjustment
	operator string
	expected time.Time
	zoned    bool
	now      bool
	pattern  *datePattern
}

// Preserve the parsing behavior of the original eight published formats.
var actualDateLayouts = map[string]string{
	"yyyy-MM-dd": time.DateOnly, "dd/MM/yyyy": "02/01/2006", "MM/dd/yyyy": "01/02/2006",
	"yyyyMMdd": "20060102", "yyyy-MM-dd HH:mm:ss": time.DateTime,
	"yyyy-MM-dd'T'HH:mm:ss":        "2006-01-02T15:04:05",
	"yyyy-MM-dd'T'HH:mm:ssXXX":     time.RFC3339,
	"yyyy-MM-dd'T'HH:mm:ss.SSSXXX": "2006-01-02T15:04:05.000Z07:00",
}

func compileDate(before, after, equal *string, format, language string, adjust DateAdjustment) (*dateComparison, error) {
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
		rule = &dateComparison{operator: entry.op}
		var err error
		if rule.adjust, rule.now, err = adjust.compile(*entry.value); err != nil {
			return nil, err
		}
		if !rule.now {
			rule.expected, rule.zoned, err = parseMatcherDate(*entry.value)
			if err != nil {
				return nil, fmt.Errorf("invalid %s date", entry.op)
			}
		}
	}
	if rule == nil && adjust != (DateAdjustment{}) {
		return nil, errors.New("date adjustments require a date matcher")
	}
	var locale *datelocale.Locale
	if language != "" {
		if format == "" {
			return nil, errors.New("actualLocale requires actualFormat")
		}
		var err error
		locale, err = datelocale.Lookup(language)
		if err != nil {
			return nil, err
		}
	}
	if format != "" {
		if rule == nil {
			return nil, errors.New("actualFormat requires a date matcher")
		}
		var err error
		rule.pattern, err = compileLocalePattern(format, false, locale)
		if err != nil {
			return nil, err
		}
		rule.pattern.resolution = localDateMatch
		if rule.zoned || rule.now {
			rule.pattern.resolution = zonedDateMatch
		}
	}
	return rule, nil
}

// WireMock date matchers try YearMonth and Year after a full date. The
// unformatted parseDate template helper has a different input grammar.
func parseMatcherDate(value string) (time.Time, bool, error) {
	var layout string
	switch len(value) {
	case len("2006"):
		layout = "2006"
	case len("2006-01"):
		layout = "2006-01"
	default:
		return parseDate(value)
	}
	t, err := time.Parse(layout, value)
	return t, false, err
}

func parseDate(value string) (time.Time, bool, error) {
	if len(value) > 10 && (value[10] == 'T' || value[10] == 't') && value[4] == '-' {
		return parseISODateTime(value)
	}
	if len(value) == len(time.DateOnly) {
		t, err := time.Parse(time.DateOnly, value)
		return t, false, err
	}
	t, err := parseHTTPDate(value)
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
	return m.matchesIn(value, now, time.Local)
}

func (m *dateComparison) matchesIn(value string, now time.Time, local *time.Location) bool {
	var actual time.Time
	var actualZoned bool
	var err error
	if m.pattern != nil {
		actual, actualZoned, err = m.pattern.parse(value)
	} else {
		actual, actualZoned, err = parseMatcherDate(value)
	}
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
		// Local parsers encode the wall clock in UTC. Resolve it once using
		// the system zone, including skipped and repeated local times.
		actual = resolveLocalDateTime(actual, local)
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
