package models

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

// Keep literals out of Go's reference-time layout: quoted Java text such as
// 'Jan 2006' must match verbatim, even though it has special meaning to Go.
type datePattern struct {
	template      bool
	timestampUnit string
	match         *regexp.Regexp
	fields        []string
	legacy        string
	legacyZoned   bool
}

func compileDatePattern(pattern string) (*datePattern, error) {
	return compilePattern(pattern, false)
}

func compilePattern(pattern string, template bool) (*datePattern, error) {
	if len(pattern) > 4096 {
		return nil, errors.New("date pattern too long")
	}
	switch {
	case strings.EqualFold(pattern, "unix"):
		return &datePattern{template: template, timestampUnit: "unix"}, nil
	case strings.EqualFold(pattern, "epoch"):
		return &datePattern{template: template, timestampUnit: "epoch"}, nil
	}
	if layout, ok := actualDateLayouts[pattern]; ok && !template {
		return &datePattern{legacy: layout, legacyZoned: strings.HasSuffix(pattern, "XXX")}, nil
	}
	p := &datePattern{template: template}
	var expr strings.Builder
	expr.WriteString("^")
	quoted := false
	depth := 0
	for i := 0; i < len(pattern); {
		c := pattern[i]
		switch {
		case c == '\'':
			i++
			if i < len(pattern) && pattern[i] == '\'' {
				expr.WriteByte('\'')
				i++
			} else {
				quoted = !quoted
			}
		case !template && !quoted && c == '[':
			depth++
			if depth > 16 {
				return nil, errors.New("too many nested date sections")
			}
			expr.WriteString("(?:")
			i++
		case !template && !quoted && c == ']':
			if depth == 0 {
				return nil, errors.New("unexpected end of optional date section")
			}
			depth--
			expr.WriteString(")?")
			i++
		case !quoted && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'):
			end := i + 1
			for end < len(pattern) && pattern[end] == c {
				end++
			}
			token := pattern[i:end]
			field := dateFieldExpression(token)
			if template {
				switch c {
				case 'S':
					field = "[0-9]{1,3}"
				case 'u':
					field = "[0-9]{1,2}"
				case 'Y':
					field = dateFieldExpression(strings.Repeat("y", len(token)))
					if token == "Y" {
						field = "[0-9]{1,4}"
					}
				case 'w', 'W', 'F', 'k', 'K':
					field = "[0-9]{1,2}"
				case 'E':
					if len(token) >= 4 {
						field = "[A-Za-z]+"
					}
				case 'x', 'V', 'e', 'c':
					field = ""
				}
			}
			if field == "" {
				return nil, fmt.Errorf("unsupported date field %q", token)
			}
			p.fields = append(p.fields, token)
			expr.WriteString("(" + field + ")")
			i = end
		default:
			if !template && !quoted && strings.ContainsRune("{}#", rune(c)) {
				return nil, fmt.Errorf("reserved date pattern character %q", c)
			}
			end := i + 1
			for end < len(pattern) && pattern[end] >= 128 {
				end++
			}
			expr.WriteString(regexp.QuoteMeta(pattern[i:end]))
			i = end
		}
	}
	if quoted || depth != 0 || len(p.fields) == 0 {
		return nil, errors.New("incomplete date pattern")
	}
	expr.WriteString("$")
	var err error
	p.match, err = regexp.Compile(expr.String())
	return p, err
}

func dateFieldExpression(token string) string {
	switch token {
	case "yyyy", "uuuu", "YYYY":
		return "[0-9]{4}"
	case "yy", "uu", "YY", "ww", "ee", "MM", "dd", "HH", "hh", "mm", "ss":
		return "[0-9]{2}"
	case "Y":
		return "[0-9]{1,4}"
	case "w":
		return "[0-9]{1,2}"
	case "W", "e", "c":
		return "[0-9]"
	case "M", "d", "H", "h", "m", "s":
		return "[0-9]{1,2}"
	case "MMM", "eee", "ccc", "EEE", "E", "EE":
		return "[A-Za-z]{3}"
	case "MMMM", "eeee", "cccc", "EEEE":
		return "[A-Za-z]+"
	case "a":
		return "AM|PM"
	case "D":
		return "[0-9]{1,3}"
	case "DD":
		return "[0-9]{2,3}"
	case "DDD":
		return "[0-9]{3}"
	case "VV":
		return "[A-Za-z][A-Za-z0-9+_/-]*"
	case "Z", "xx":
		return "[+-][0-9]{4}"
	case "XXX":
		return "Z|[+-][0-9]{2}:[0-9]{2}"
	case "xxx":
		return "[+-][0-9]{2}:[0-9]{2}"
	case "XX":
		return "Z|[+-][0-9]{4}"
	case "X":
		return "Z|[+-][0-9]{2}(?:[0-9]{2})?"
	case "x":
		return "[+-][0-9]{2}(?:[0-9]{2})?"
	}
	if token[0] == 'S' && len(token) <= 9 {
		return fmt.Sprintf("[0-9]{%d}", len(token))
	}
	return ""
}

func dateZoneOffset(value string) (int, error) {
	if value == "Z" {
		return 0, nil
	}
	digits := strings.ReplaceAll(value[1:], ":", "")
	h, _ := strconv.Atoi(digits[:2])
	m := 0
	if len(digits) > 2 {
		m, _ = strconv.Atoi(digits[2:])
	}
	if h > 18 || m >= 60 || h == 18 && m != 0 {
		return 0, errors.New("invalid UTC offset")
	}
	n := h*3600 + m*60
	if value[0] == '-' {
		n = -n
	}
	return n, nil
}

func (p *datePattern) parse(input string) (time.Time, bool, error) {
	if p.timestampUnit != "" {
		n, err := strconv.ParseInt(input, 10, 64)
		if err != nil {
			return time.Time{}, false, errors.New("timestamp requires a signed integer")
		}
		if p.timestampUnit == "unix" {
			if n > math.MaxInt64/1000 || n < math.MinInt64/1000 {
				return time.Time{}, false, errors.New("timestamp outside millisecond range")
			}
			n *= 1000
		}
		t := time.UnixMilli(n).UTC()
		if p.template && (t.Year() < 1 || t.Year() > 9999) {
			return time.Time{}, false, errors.New("timestamp outside calendar range")
		}
		return t, true, nil
	}
	if p.legacy != "" {
		t, err := time.Parse(p.legacy, input)
		return t, p.legacyZoned, err
	}
	match := p.match.FindStringSubmatch(input)
	if match == nil {
		return time.Time{}, false, errors.New("date does not match pattern")
	}
	var layout, values strings.Builder
	loc := time.UTC
	var offset *int
	clock := dateClock{hour24: -1, hour12: -1}
	week := templateWeekDate{weekday: -1, monthWeek: -1}
	seen := map[string]string{}
	var hasYear, hasMonth, hasDay, hasOrdinal, hasZone bool
	for i, token := range p.fields {
		v := match[i+1]
		if v == "" {
			continue
		}
		field := ""
		switch token[0] {
		case 'Y', 'w', 'W', 'F':
			n, _ := strconv.Atoi(v)
			if token == "YY" {
				n += 2000
			}
			if err := week.setNumber(token[0], n, p.template); err != nil {
				return time.Time{}, false, err
			}
			continue
		case 'y', 'u':
			if p.template && token[0] == 'u' {
				n, _ := strconv.Atoi(v)
				if n < 1 || n > 7 {
					return time.Time{}, false, errors.New("invalid numeric weekday")
				}
				if err := week.setWeekday(time.Weekday(n % 7)); err != nil {
					return time.Time{}, false, err
				}
				continue
			}
			field = "2006"
			hasYear = true
			if len(v) == 2 {
				v = "20" + v
			}
		case 'M':
			hasMonth = true
			switch len(token) {
			case 3:
				field = "Jan"
			case 4:
				field = "January"
			default:
				field = "1"
			}
		case 'd':
			field = "2"
			hasDay = true
		case 'D':
			field = "002"
			hasOrdinal = true
			v = strings.Repeat("0", 3-len(v)) + v
		case 'H', 'h', 'k', 'K', 'a':
			if err := clock.set(token[0], v); err != nil {
				return time.Time{}, false, err
			}
			continue
		case 'm':
			field = "4"
		case 's':
			field = "5"
		case 'S':
			if p.template {
				v = strings.Repeat("0", 3-len(v)) + v
			}
			field = "." + strings.Repeat("0", len(v))
			v = "." + v
		case 'e', 'c', 'E':
			if token[0] != 'E' && len(token) <= 2 {
				n, _ := strconv.Atoi(v)
				if n < 1 || n > 7 {
					return time.Time{}, false, errors.New("localized weekday must be 1 to 7")
				}
				if err := week.setWeekday(time.Weekday(n - 1)); err != nil {
					return time.Time{}, false, err
				}
				continue
			}
			day, err := parseEnglishWeekday(v, len(token) >= 4, p.template)
			if err != nil {
				return time.Time{}, false, err
			}
			if err := week.setWeekday(day); err != nil {
				return time.Time{}, false, err
			}
			continue
		case 'V':
			if v == "Local" {
				return time.Time{}, false, errors.New("expected an IANA zone ID")
			}
			var err error
			loc, err = time.LoadLocation(v)
			if err != nil {
				return time.Time{}, false, err
			}
			hasZone = true
			continue
		case 'X', 'x', 'Z':
			n, err := dateZoneOffset(v)
			if err != nil {
				return time.Time{}, false, err
			}
			offset = &n
			continue
		}
		// The Go parser lets a later occurrence overwrite the first. Prevent
		// contradictory repeated year, month and clock fields from matching.
		check := strings.TrimLeft(v, "0")
		key := field
		if token[0] == 'M' && len(token) >= 3 {
			month, err := time.Parse(field, v)
			if err != nil {
				return time.Time{}, false, err
			}
			key, check = "1", strconv.Itoa(int(month.Month()))
		}
		if previous, ok := seen[key]; ok && previous != check {
			return time.Time{}, false, errors.New("conflicting date fields")
		}
		seen[key] = check
		layout.WriteString(field + "|")
		values.WriteString(v + "|")
	}
	if !hasYear || !(hasMonth && hasDay || hasOrdinal) {
		var inferred time.Time
		var err error
		if p.template {
			inferred, err = week.infer(seen)
		} else {
			inferred, err = week.resolveMatcher(seen)
		}
		if err != nil {
			return time.Time{}, false, err
		}
		layout.WriteString("2006|01|02|")
		values.WriteString(inferred.Format("2006|01|02|"))
	}
	hour, err := clock.resolve(p.template)
	if err != nil {
		return time.Time{}, false, err
	}
	layout.WriteString("15|")
	values.WriteString(strconv.Itoa(hour) + "|")
	zone := loc
	if offset != nil {
		zone = time.FixedZone("", *offset)
	}
	t, err := time.ParseInLocation(layout.String(), values.String(), zone)
	if err != nil {
		return time.Time{}, false, err
	}
	if hasZone && offset != nil {
		t = t.In(loc)
		if _, actual := t.Zone(); actual != *offset {
			return time.Time{}, false, errors.New("offset does not match named zone")
		}
	}
	if err := week.validate(t); err != nil {
		return time.Time{}, false, err
	}
	return t, hasZone || offset != nil, nil
}
