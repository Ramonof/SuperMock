package models

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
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

// FormatTemplateDate implements the numeric and English textual fields of the
// Java SimpleDateFormat used for response templates.
func FormatTemplateDate(t time.Time, format string) (string, error) {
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
		v, err := dateTextField(t, c, end-i)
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

func dateTextField(t time.Time, field byte, width int) (string, error) {
	var n int
	switch field {
	case 'G':
		if t.Year() > 0 {
			return "AD", nil
		}
		return "BC", nil
	case 'y', 'Y', 'w':
		y := t.Year()
		if field != 'y' {
			// English (US) calendar: Sunday starts a week and Jan 1 belongs to week 1.
			start := time.Date(y, 1, 1, 0, 0, 0, 0, t.Location())
			n = (t.YearDay()-1+int(start.Weekday()))/7 + 1
			if t.Month() == 12 && t.Day()+6-int(t.Weekday()) > 31 {
				y++
				n = 1
			}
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
	case 'M':
		if width == 3 {
			return t.Format("Jan"), nil
		}
		if width >= 4 {
			return t.Month().String(), nil
		}
		n = int(t.Month())
	case 'W':
		n = (t.Day()-1+int(time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location()).Weekday()))/7 + 1
	case 'D':
		n = t.YearDay()
	case 'd':
		n = t.Day()
	case 'F':
		n = (t.Day()-1)/7 + 1
	case 'E':
		if width >= 4 {
			return t.Weekday().String(), nil
		}
		return t.Format("Mon"), nil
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
		return t.Format("PM"), nil
	case 'm':
		n = t.Minute()
	case 's':
		n = t.Second()
	case 'S':
		n = t.Nanosecond() / int(time.Millisecond)
	case 'z':
		if width >= 4 {
			return "", errors.New("long localized zone names are unavailable")
		}
		name, _ := t.Zone()
		return name, nil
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
	format  string
	pattern *datePattern
}

func NewTemplateDateParser(format string) (TemplateDateParser, error) {
	p := TemplateDateParser{format: format}
	switch format {
	case "", "epoch", "unix":
		return p, nil
	}
	pattern, err := compilePattern(format, true)
	p.pattern = pattern
	return p, err
}

func (p TemplateDateParser) Parse(input string) (time.Time, error) {
	switch p.format {
	case "":
		t, _, err := parseDate(input)
		return t, err
	case "epoch", "unix":
		n, err := strconv.ParseInt(input, 10, 64)
		if err != nil {
			return time.Time{}, errors.New("timestamp requires a signed integer")
		}
		var t time.Time
		if p.format == "unix" {
			t = time.Unix(n, 0)
		} else {
			t = time.UnixMilli(n)
		}
		t = t.UTC()
		if t.Year() < 1 || t.Year() > 9999 {
			return time.Time{}, errors.New("timestamp outside calendar range")
		}
		return t, nil
	default:
		t, _, err := p.pattern.parse(input)
		return t, err
	}
}
