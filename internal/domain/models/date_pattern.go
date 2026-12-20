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

	"SuperStub/internal/domain/models/datelocale"
)

// The same input grammar is shared by CSV, parseDate and request matchers.
// Only a zoned comparison or parseDate needs to resolve a region to an instant.
type dateResolution uint8

const (
	strictDateFields dateResolution = iota
	templateDateValue
	localDateMatch
	zonedDateMatch
)

// Keep literals out of Go's reference-time layout: quoted Java text such as
// 'Jan 2006' must match verbatim, even though it has special meaning to Go.
type datePattern struct {
	locale        *datelocale.Locale
	template      bool
	resolution    dateResolution
	hasClock      bool
	hasEra        bool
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
	return compileLocalePattern(pattern, template, nil)
}

func compileLocalePattern(pattern string, template bool, locale *datelocale.Locale) (*datePattern, error) {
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
	p := &datePattern{template: template, locale: locale}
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
			if field == "" && !template {
				field = matcherDateField(token)
			}
			if c == 'L' {
				field = dateFieldExpression(strings.Repeat("M", len(token)))
			}
			if template {
				switch c {
				case 'z', 'Z':
					field = dateZoneExpression
				case 'G':
					field = "(?i:AD|BC)"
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
				case 'y':
					if len(token) == 1 {
						field = "[0-9]{1,4}"
					}
				case 'x', 'V', 'e', 'c':
					field = ""
				}
			}
			if template {
				if digits := templateNumberDigits(c); digits > 0 && len(token) > digits {
					padded := strings.Repeat("0", len(token)-digits) + fmt.Sprintf("[0-9]{%d}", digits)
					// Keep accepting short forms already supported by parseDate.
					if field != "" {
						padded = "(?:" + padded + "|" + field + ")"
					}
					field = padded
				}
				if token == "yyy" || token == "YYY" {
					field = "[0-9]{3,4}"
				}
			}
			if field == "" {
				return nil, fmt.Errorf("unsupported date field %q", token)
			}
			if locale != nil && (c == 'z' || c == 'Z' && template) {
				field = locale.ZonePattern() + "|" + dateZoneExpression
			} else if labels := p.symbols(token); len(labels) > 0 {
				field = symbolExpression(labels, template)
			}
			if token == "zzzz" && locale == nil {
				field = datelocale.EnglishZonePattern() + "|" + field
			}
			if c == 'z' {
				// A textual zone can also be a region ID. Keep the numeric Z
				// field separate, even when it accepts legacy zone labels.
				field = `[A-Za-z][A-Za-z0-9_+-]*(?:/[A-Za-z0-9_+-]+)+|` + field
			}
			if expr.Len()+len(field) > 128<<10 {
				return nil, errors.New("date expression too large")
			}
			p.hasClock = p.hasClock || strings.ContainsRune("HkhKNA", rune(c))
			p.hasEra = p.hasEra || c == 'G'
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

// SimpleDateFormat repeats numeric letters to set the minimum display
// width. Extra positions are padding, not additional precision.
func templateNumberDigits(field byte) int {
	switch field {
	case 'y', 'Y':
		return 4
	case 'D', 'S':
		return 3
	case 'd', 'H', 'h', 'k', 'K', 'm', 's', 'F', 'W', 'w', 'u':
		return 2
	}
	return 0
}

// Additional DateTimeFormatter syntax must not change the response
// template parser, which uses SimpleDateFormat.
func matcherDateField(token string) string {
	if len(token) <= 19 && strings.ContainsRune("AnN", rune(token[0])) {
		return fmt.Sprintf("[0-9]{%d,19}", len(token))
	}
	switch token {
	case "k", "K":
		return "[0-9]{1,2}"
	case "kk", "KK":
		return "[0-9]{2}"
	case "XXXX":
		return "Z|[+-][0-9]{4}(?:[0-9]{2})?"
	case "xxxx":
		return "[+-][0-9]{4}(?:[0-9]{2})?"
	case "XXXXX", "ZZZZZ":
		return "Z|[+-][0-9]{2}:[0-9]{2}(?::[0-9]{2})?"
	case "xxxxx":
		return "[+-][0-9]{2}:[0-9]{2}(?::[0-9]{2})?"
	}
	return ""
}

func dateFieldExpression(token string) string {
	switch token {
	case "G", "GG", "GGG":
		return "AD|BC"
	case "GGGG":
		return "Anno Domini|Before Christ"
	case "GGGGG":
		return "A|B"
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
	case "z", "zz", "zzz", "zzzz":
		return dateZoneExpression
	case "Z", "ZZ", "ZZZ", "xx":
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
	m, s := 0, 0
	if len(digits) >= 4 {
		m, _ = strconv.Atoi(digits[2:4])
	}
	if len(digits) == 6 {
		s, _ = strconv.Atoi(digits[4:])
	}
	if h > 18 || m >= 60 || s >= 60 || h == 18 && (m != 0 || s != 0) {
		return 0, errors.New("invalid UTC offset")
	}
	n := h*3600 + m*60 + s
	if value[0] == '-' {
		n = -n
	}
	return n, nil
}

type dateEra struct {
	present bool
	shift   int
}

// Go's layout parser accepts unsigned four-digit years. Shift BC dates by
// complete 400-year Gregorian cycles so leap days and weekdays stay intact.
// 1 BC is astronomical year zero, 2 BC is year -1, and so on.
func (p *datePattern) readEra(values []string) (dateEra, error) {
	var era dateEra
	if !p.hasEra {
		return era, nil
	}
	bc := false
	year := 1970
	for i, token := range p.fields {
		value := values[i]
		if value == "" {
			continue
		}
		switch token[0] {
		case 'G':
			before := value[0] == 'B' || value[0] == 'b'
			if era.present && before != bc {
				return era, errors.New("conflicting eras")
			}
			era.present, bc = true, before
		case 'y', 'Y':
			year, _ = strconv.Atoi(value)
			if len(token) == 2 {
				year += 2000
			}
		}
	}
	if bc {
		if year == 0 {
			return era, errors.New("zero is not a year of era")
		}
		era.shift = ((year + 399) / 400) * 400
	}
	return era, nil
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
	return p.parseFields(match)
}

func (p *datePattern) textRegion(token, value string) string {
	if token[0] != 'z' {
		return ""
	}
	if strings.Contains(value, "/") && (p.locale == nil || !p.locale.HasZoneLabel(value)) {
		return value
	}
	if token == "zzzz" && p.locale == nil && p.hasClock {
		return datelocale.EnglishZoneRegion(value)
	}
	return ""
}

func (p *datePattern) parseFields(match []string) (time.Time, bool, error) {
	if p.locale != nil {
		if err := p.canonicalize(match[1:]); err != nil {
			return time.Time{}, false, err
		}
	}
	era, err := p.readEra(match[1:])
	if err != nil {
		return time.Time{}, false, err
	}
	var layout, values strings.Builder
	loc := time.UTC
	var offset *int
	var zoneLabels []string
	clock := newDateClock()
	week := templateWeekDate{locale: p.locale, weekday: -1, monthWeek: -1}
	seen := map[string]string{}
	var hasYear, hasMonth, hasDay, hasOrdinal, hasZone bool
	for i, token := range p.fields {
		v := match[i+1]
		if v == "" {
			continue
		}
		if p.template {
			if digits := templateNumberDigits(token[0]); digits > 0 && len(v) > digits {
				// The pattern above admits only zeros in these positions.
				v = v[len(v)-digits:]
			}
		}
		field := ""
		if region := p.textRegion(token, v); region != "" {
			token, v = "VV", region
		}
		switch token[0] {
		case 'G':
			continue
		case 'Y', 'w', 'W', 'F':
			n, _ := strconv.Atoi(v)
			if token == "YY" {
				n += 2000
			}
			if token[0] == 'Y' && era.shift != 0 {
				n = 1 - n + era.shift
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
			if len(token) == 1 || len(token) == 3 {
				v = strings.Repeat("0", 4-len(v)) + v
			} else if len(v) == 2 {
				v = "20" + v
			}
			if era.present {
				year, _ := strconv.Atoi(v)
				if token[0] == 'y' {
					if year == 0 {
						return time.Time{}, false, errors.New("zero is not a year of era")
					}
					if era.shift != 0 {
						year = 1 - year + era.shift
					}
				} else {
					if (year == 0) != (era.shift != 0) {
						return time.Time{}, false, errors.New("year conflicts with era")
					}
					year += era.shift
				}
				v = fmt.Sprintf("%04d", year)
			}
		case 'M', 'L':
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
		case 'H', 'h', 'k', 'K', 'a', 'm', 's', 'S', 'n', 'N', 'A':
			if token[0] == 'S' {
				if p.template {
					v = strings.Repeat("0", 3-len(v)) + v
				}
				v += strings.Repeat("0", 9-len(v))
			}
			// DateTimeFormatter's SMART resolver also accepts zero for
			// clock-hour-of-day. SimpleDateFormat CSV fields stay strict.
			if !p.template && token[0] == 'k' && (v == "0" || v == "00") {
				v = "24"
			}
			if err := clock.set(token[0], v); err != nil {
				return time.Time{}, false, err
			}
			continue
		case 'e', 'c', 'E':
			if token[0] != 'E' && len(token) <= 2 {
				n, _ := strconv.Atoi(v)
				if n < 1 || n > 7 {
					return time.Time{}, false, errors.New("localized weekday must be 1 to 7")
				}
				if err := week.setWeekday((p.locale.FirstDay() + time.Weekday(n-1)) % 7); err != nil {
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
			if hasZone && v != loc.String() {
				return time.Time{}, false, errors.New("conflicting time zone IDs")
			}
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
		case 'X', 'x', 'Z', 'z':
			var n int
			var err error
			if token[0] == 'z' || token[0] == 'Z' && p.template {
				if p.locale != nil && p.locale.HasZoneLabel(v) && !asciiGMTOffset.MatchString(v) {
					zoneLabels = append(zoneLabels, v)
					continue
				}
				n, err = namedDateOffset(v)
			} else {
				n, err = dateZoneOffset(v)
			}
			if offset != nil && *offset != n {
				return time.Time{}, false, errors.New("conflicting UTC offsets")
			}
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
		if (token[0] == 'M' || token[0] == 'L') && len(token) >= 3 {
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
	if era.shift != 0 && !hasYear && week.year == 0 && p.template {
		seen["2006"] = strconv.Itoa(era.shift + 1 - 1970)
	}
	// An explicit YearMonth or Year is a calendar period. A request matcher
	// compares midnight on its first day. Go already defaults omitted month
	// and day fields to January and 1 when parsing the layout below.
	// parseDate accepts a Year or YearMonth with an explicit modern pattern,
	// but needs a complete date if clock or zone fields are also supplied.
	periodAllowed := p.resolution == localDateMatch || p.resolution == zonedDateMatch ||
		(p.resolution == templateDateValue && !p.template && clock == newDateClock() &&
			!hasZone && offset == nil && len(zoneLabels) == 0)
	partial := periodAllowed &&
		hasYear && !hasDay && !hasOrdinal && week.weekday < 0 && week.year == 0 &&
		week.number == 0 && week.monthWeek < 0 && week.occurrence == 0
	if !partial && (!hasYear || !(hasMonth && hasDay || hasOrdinal)) {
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
	withoutTime := partial || clock.hour24 < 0 && clock.hour12 < 0
	if p.resolution == templateDateValue && hasZone && withoutTime {
		return time.Time{}, false, errors.New("a region in parseDate requires a time of day")
	}
	hour, err := clock.resolve(p.template)
	if err != nil {
		return time.Time{}, false, err
	}
	fraction, err := clock.fraction()
	if err != nil {
		return time.Time{}, false, err
	}
	layout.WriteString("15|4|5|")
	values.WriteString(strconv.Itoa(hour) + "|" + strconv.Itoa(max(clock.minute, 0)) + "|" + strconv.Itoa(max(clock.second, 0)) + "|")
	if len(zoneLabels) > 0 {
		id := ""
		if hasZone {
			id = loc.String()
		}
		resolved, err := p.locale.ResolveZone(zoneLabels, id, offset)
		if err != nil {
			return time.Time{}, false, err
		}
		offset = &resolved
	}
	// A formatter can read the original LocalDateTime even if the supplied
	// zone would move it across a gap. With no clock WireMock falls back
	// to LocalDate.atStartOfDay(), after validating the zone syntax.
	if p.resolution == localDateMatch || p.resolution == zonedDateMatch && withoutTime {
		loc, hasZone, offset = time.UTC, false, nil
	}
	resolveRegion := hasZone && p.resolution != strictDateFields
	zone := loc
	if offset != nil {
		zone = time.FixedZone("", *offset)
	} else if resolveRegion {
		// Validate the original wall clock before resolving gaps or overlaps.
		zone = time.UTC
	}
	t, err := time.ParseInLocation(layout.String(), values.String(), zone)
	if err != nil {
		return time.Time{}, false, err
	}
	t = t.Add(fraction)
	if err := week.validate(t); err != nil {
		return time.Time{}, false, err
	}
	if era.shift != 0 {
		t = t.AddDate(-era.shift, 0, 0)
	}
	if era.present && (t.Year() <= 0) != (era.shift != 0) {
		return time.Time{}, false, errors.New("date conflicts with era")
	}
	if partial {
		return t.Truncate(24 * time.Hour), false, nil
	}
	if resolveRegion {
		if offset == nil {
			t = resolveLocalDateTime(t, loc)
		} else {
			// An explicit offset identifies the instant, even in an overlap.
			t = t.In(loc)
		}
	} else if hasZone && offset != nil {
		t = t.In(loc)
		if _, actual := t.Zone(); actual != *offset {
			return time.Time{}, false, errors.New("offset does not match named zone")
		}
	}
	return t, hasZone || offset != nil, nil
}
