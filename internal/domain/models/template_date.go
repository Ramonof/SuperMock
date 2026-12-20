package models

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"SuperStub/internal/domain/models/datelocale"
)

// TemplateDateOffset uses the same units and month-end arithmetic as date matchers.
func TemplateDateOffset(value string) (DateAdjustment, error) {
	parts := strings.Fields(value)
	if len(parts) != 2 {
		return DateAdjustment{}, errors.New("date offset requires a number and a unit")
	}
	n, err := strconv.Atoi(parts[0])
	if err != nil {
		return DateAdjustment{}, errors.New("invalid date offset")
	}
	a, _, err := (DateAdjustment{ExpectedOffset: &n, ExpectedOffsetUnit: parts[1]}).compile("")
	return a, err
}

func (a DateAdjustment) Apply(t time.Time) time.Time { return a.expectedDate(t) }

func TemplateDateTruncation(boundary string) (DateAdjustment, error) {
	if boundary == "" {
		return DateAdjustment{}, errors.New("missing date truncation")
	}
	a, _, err := (DateAdjustment{TruncateExpected: boundary}).compile("")
	return a, err
}

// FormatTemplateDate preserves the default English (US) locale.
func FormatTemplateDate(t time.Time, format string) (string, error) {
	return FormatTemplateDateLocale(t, format, nil)
}

func FormatTemplateDateLocale(t time.Time, format string, locale *datelocale.Locale) (string, error) {
	if len(format) > 4096 {
		return "", errors.New("date format too long")
	}
	var out strings.Builder
	quoted := false
	for i := 0; i < len(format); {
		c := format[i]
		if c == '\'' {
			i++
			if i < len(format) && format[i] == '\'' {
				out.WriteByte('\'')
				i++
			} else {
				quoted = !quoted
			}
			continue
		}
		if quoted || !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			out.WriteByte(c)
			i++
			continue
		}
		end := i + 1
		for end < len(format) && format[end] == c {
			end++
		}
		v, err := dateTextField(t, c, end-i, locale)
		if err != nil {
			return "", err
		}
		out.WriteString(v)
		i = end
	}
	if quoted {
		return "", errors.New("unclosed date format literal")
	}
	return out.String(), nil
}

func dateTextField(t time.Time, field byte, width int, locale *datelocale.Locale) (string, error) {
	var n int
	switch field {
	case 'G':
		if t.Year() > 0 {
			return locale.Names('G', 1)[1], nil
		}
		return locale.Names('G', 1)[0], nil
	case 'y', 'Y', 'w':
		y := t.Year()
		if field != 'y' {
			y, n = locale.Week(t)
		}
		if field != 'w' {
			n = y
			if n <= 0 {
				n = 1 - n
			}
			if width == 2 {
				n %= 100
			}
		}
	case 'M', 'L':
		if width >= 3 {
			return locale.Names(field, width)[int(t.Month())-1], nil
		}
		n = int(t.Month())
	case 'W':
		n = locale.MonthWeek(t)
	case 'D':
		n = t.YearDay()
	case 'd':
		n = t.Day()
	case 'F':
		n = (t.Day()-1)/7 + 1
	case 'E', 'c':
		return locale.Names(field, width)[t.Weekday()], nil
	case 'u':
		n = (int(t.Weekday())+6)%7 + 1
	case 'H':
		n = t.Hour()
	case 'k':
		n = t.Hour()
		if n == 0 {
			n = 24
		}
	case 'K':
		n = t.Hour() % 12
	case 'h':
		n = t.Hour() % 12
		if n == 0 {
			n = 12
		}
	case 'a':
		return locale.Names(field, width)[t.Hour()/12], nil
	case 'B':
		return locale.Period(t), nil
	case 'm':
		n = t.Minute()
	case 's':
		n = t.Second()
	case 'S':
		n = t.Nanosecond() / int(time.Millisecond)
	case 'z':
		if locale != nil {
			return locale.ZoneName(t, width), nil
		}
		return formatDateZone(t, width), nil
	case 'Z':
		return t.Format("-0700"), nil
	case 'X':
		switch width {
		case 1:
			return t.Format("Z07"), nil
		case 2:
			return t.Format("Z0700"), nil
		case 3:
			return t.Format("Z07:00"), nil
		}
		return "", errors.New("expected X, XX or XXX")
	default:
		return "", fmt.Errorf("unknown date format field %q", field)
	}
	return fmt.Sprintf("%0*d", width, n), nil
}

// TemplateDateParser's zero value reads an ISO date or timestamp.
type TemplateDateParser struct {
	pattern *datePattern
	region  *datePattern
}

func NewTemplateDateParser(format string) (TemplateDateParser, error) {
	return NewLocalizedDateParser(format, nil)
}

func NewLocalizedDateParser(format string, locale *datelocale.Locale) (TemplateDateParser, error) {
	if format == "" {
		return TemplateDateParser{}, nil
	}
	pattern, err := compileLocalePattern(format, !useDateTimeFormatter(format), locale)
	if err != nil {
		return TemplateDateParser{}, err
	}
	pattern.resolution = templateDateValue
	parser := TemplateDateParser{pattern: pattern}
	// A region in z selects DateTimeFormatter semantics, including the
	// precision of S. Preserve the legacy parser for short zone labels.
	if pattern.template {
		for _, token := range pattern.fields {
			if token[0] == 'z' {
				if modern, err := compileLocalePattern(format, false, locale); err == nil {
					modern.resolution = templateDateValue
					parser.region = modern
				}
				break
			}
		}
	}
	return parser, nil
}

// Distinguish a proleptic year in parseDate from the padded weekday
// accepted by older templates. Quoted text never selects a parser.
func useDateTimeFormatter(format string) bool {
	var quoted, year, proleptic bool
	var clock, extendedOffset, datedField bool
	for i := 0; i < len(format); {
		c := format[i]
		i++
		if c == '\'' {
			quoted = !quoted
			continue
		}
		if quoted {
			continue
		}
		start := i - 1
		for i < len(format) && format[i] == c {
			i++
		}
		switch c {
		case '[', ']', 'V':
			return true
		case 'x', 'X':
			extendedOffset = extendedOffset || c == 'x' || i-start > 3
		case 'H', 'k', 'K', 'h':
			clock = true
		case 'A', 'N':
			clock, datedField = true, true
		case 'n', 'e', 'c':
			datedField = true
		case 'y', 'Y':
			year = true
		case 'u':
			proleptic = proleptic || i-start == 4
		}
	}
	// An offset without a clock cannot identify an instant.
	return proleptic && !year || extendedOffset && clock || datedField && year
}

// PreservesZone also accounts for a region read through z. In legacy
// patterns the same field can instead supply a fixed offset or abbreviation.
func (p TemplateDateParser) PreservesZone(t time.Time) bool {
	return p.pattern != nil && (!p.pattern.template || strings.Contains(t.Location().String(), "/"))
}

func (p TemplateDateParser) Parse(input string) (time.Time, error) {
	t, _, err := p.ParseWithZone(input)
	return t, err
}

// ParseWithZone reports whether the parsed date should keep its zone when
// passed to another date helper. A UTC offset and a local clock are distinct
// even when both are represented by time.UTC.
func (p TemplateDateParser) ParseWithZone(input string) (time.Time, bool, error) {
	if p.pattern == nil {
		return parseDate(input)
	}
	if p.region != nil && strings.ContainsAny(input, "/ ") {
		if match := p.region.match.FindStringSubmatch(input); match != nil {
			for i, token := range p.region.fields {
				if p.region.textRegion(token, match[i+1]) != "" {
					t, _, err := p.region.parseFields(match)
					return t, p.PreservesZone(t), err
				}
			}
		}
	}
	t, _, err := p.pattern.parse(input)
	return t, p.PreservesZone(t), err
}

// Resolve a local wall clock encoded in UTC. Try the earlier offset first:
// an overlap chooses the first occurrence, and a gap moves forward by the
// transition duration (which can be different from one hour).
func resolveLocalDateTime(wall time.Time, loc *time.Location) time.Time {
	probe := wall.Add(-24 * time.Hour).In(loc)
	for {
		_, offset := probe.Zone()
		candidate := wall.Add(-time.Duration(offset) * time.Second).In(loc)
		_, end := probe.ZoneBounds()
		if end.IsZero() || !end.After(probe) || candidate.Before(end) {
			return candidate
		}
		_, after := end.Zone()
		if wall.Add(-time.Duration(after) * time.Second).Before(end) {
			return candidate // missing local time
		}
		probe = end
	}
}
