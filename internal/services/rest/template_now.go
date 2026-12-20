package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/domain/models/datelocale"
)

type boundDate struct {
	instant      time.Time
	preserveZone bool
}

func (r *templateRenderer) boundDate(part templatePart) *boundDate {
	if part.field == "variable" && len(part.properties) == 0 {
		return r.variables[part.key].date
	}
	return nil
}

type calendarConfig struct {
	locale       *datelocale.Locale
	style, clock string
	zone         *time.Location
	offset       models.DateAdjustment
	format       string
	inputPattern string
	parser       models.TemplateDateParser
	preserveZone bool
}
type calendarTemplate struct {
	name    string
	input   templatePart
	base    calendarConfig
	dynamic map[string]templatePart
}

func (c *calendarConfig) set(name, key string, value any) error {
	text, ok := value.(string)
	if !ok || text == "" {
		return fmt.Errorf("%s %s requires a non-empty string", name, key)
	}
	switch key {
	case "boundary":
		adjust, err := models.TemplateDateTruncation(text)
		c.offset = adjust
		return err
	case "locale":
		locale, err := datelocale.Lookup(text)
		c.locale = locale
		return err
	case "time":
		if !datelocale.IsStyle(text) {
			return errors.New("expected full, long, medium or short time style")
		}
		c.clock = text
	case "style":
		return c.set(name, "format", text)
	case "tz", "timezone":
		if text == "Local" {
			return errors.New("expected an IANA time zone")
		}
		zone, err := time.LoadLocation(text)
		if err != nil {
			return errors.New("unknown time zone")
		}
		c.zone = zone
	case "offset":
		offset, err := models.TemplateDateOffset(text)
		if err != nil {
			return err
		}
		c.offset = offset
	case "format":
		if name == "dateFormat" {
			if datelocale.IsStyle(text) {
				c.style = text
				return nil
			}
			c.style = ""
		}
		if name == "parseDate" {
			c.inputPattern = text
			return nil
		}
		if name == "dateFormat" || text != "epoch" && text != "unix" {
			if _, err := models.FormatTemplateDate(time.Time{}, text); err != nil {
				return err
			}
		}
		c.format = text
	}
	return nil
}

func calendarStart(source string) (string, string) {
	source = strings.TrimLeft(source, " \t\r\n")
	end := strings.IndexAny(source, " \t\r\n)}")
	if end < 0 {
		return "", ""
	}
	name := source[:end]
	switch name {
	case "now", "parseDate", "date", "dateFormat", "truncateDate":
		return name, strings.TrimLeft(source[end:], " \t\r\n")
	}
	return "", ""
}

func (p *templateParser) parseCalendar(name, args, close string, depth int) (*calendarTemplate, string, error) {
	call := &calendarTemplate{name: name}
	if name == "dateFormat" {
		call.base.style = "medium"
	}
	if name != "now" {
		part, tail, err := p.operand(args, depth+1)
		if err != nil {
			return nil, "", err
		}
		call.input = part
		args = strings.TrimLeft(tail, " \t\r\n")
		if args == tail && !strings.HasPrefix(args, close) {
			return nil, "", errors.New("expected space after date argument")
		}
	}
	seen := map[string]bool{}
	for {
		if tail, ok := strings.CutPrefix(args, close); ok {
			if name == "truncateDate" && !seen["boundary"] {
				return nil, "", errors.New("truncateDate requires a calendar boundary")
			}
			if name == "parseDate" {
				var err error
				call.base.parser, err = models.NewLocalizedDateParser(call.base.inputPattern, call.base.locale)
				if err != nil {
					return nil, "", err
				}
			}
			return call, tail, nil
		}
		key, arg, ok := strings.Cut(args, "=")
		if name == "truncateDate" {
			key, arg, ok = "boundary", args, true
		}
		if name == "dateFormat" && (!ok || strings.ContainsAny(key, " \t\r\n{}()'\"")) {
			key, arg, ok = "style", args, true
			if seen["style"] {
				key = "locale"
			}
		}
		if !ok || !validCalendarOption(name, key) {
			return nil, "", fmt.Errorf("invalid %s option", name)
		}
		if seen[key] || (key == "style" && seen["format"]) || (key == "format" && seen["style"]) {
			return nil, "", fmt.Errorf("duplicate %s option %s", name, key)
		}
		seen[key] = true
		p.count++
		if p.count > 4096 {
			return nil, "", errors.New("too many template expressions")
		}
		part, rest, err := p.operand(arg, depth+1)
		if err != nil {
			return nil, "", err
		}
		if part.field == "constant" {
			if err := call.base.set(name, key, part.constant); err != nil {
				return nil, "", err
			}
		} else {
			if call.dynamic == nil {
				call.dynamic = map[string]templatePart{}
			}
			call.dynamic[key] = part
		}
		args = strings.TrimLeft(rest, " \t\r\n")
		if args == rest && !strings.HasPrefix(args, close) {
			return nil, "", errors.New("expected a space between date options")
		}
	}
}

func validCalendarOption(name, key string) bool {
	switch name {
	case "truncateDate":
		return key == "boundary"
	case "parseDate":
		return key == "format" || key == "locale"
	case "dateFormat":
		return key == "style" || key == "format" || key == "time" || key == "locale" || key == "tz"
	default:
		return key == "format" || key == "timezone" || key == "offset" || key == "locale"
	}
}

func (r *templateRenderer) calendarTime(call *calendarTemplate, scope []loopItem) (time.Time, calendarConfig, error) {
	c := call.base
	for key, part := range call.dynamic {
		v, err := r.operandValue(part, scope)
		if err != nil {
			return time.Time{}, c, err
		}
		if err := c.set(call.name, key, v); err != nil {
			return time.Time{}, c, err
		}
	}
	if call.name == "parseDate" && len(call.dynamic) > 0 {
		var err error
		c.parser, err = models.NewLocalizedDateParser(c.inputPattern, c.locale)
		if err != nil {
			return time.Time{}, c, err
		}
	}
	var t time.Time
	if call.name == "now" {
		if r.instant.IsZero() {
			r.instant = time.Now().UTC()
		}
		t = r.instant
	} else {
		var err error
		var preserveZone bool
		if date := r.boundDate(call.input); call.name != "parseDate" && date != nil {
			t = date.instant
			preserveZone = date.preserveZone
		} else if call.name != "parseDate" && call.input.calendar != nil && call.input.calendar.name != "dateFormat" {
			var inner calendarConfig
			t, inner, err = r.calendarTime(call.input.calendar, scope)
			preserveZone = inner.preserveZone
		} else {
			t, preserveZone, err = r.dateArgument(call.input, scope, c.parser)
		}
		if err != nil {
			return time.Time{}, c, err
		}
		switch call.name {
		case "parseDate", "truncateDate":
			c.preserveZone = preserveZone
		case "date":
			if c.zone == nil && preserveZone && (call.input.calendar != nil || r.boundDate(call.input) != nil) {
				c.zone = t.Location()
			}
		}
	}
	if call.name == "truncateDate" {
		return c.offset.Apply(t), c, nil
	}
	// WireMock applies offsets on the UTC timeline, including month-end
	// adjustments. The output zone only affects the displayed wall clock.
	if c.offset.ExpectedOffset != nil {
		t = c.offset.Apply(t.UTC())
	}
	if !c.preserveZone {
		if c.zone == nil {
			c.zone = time.UTC
		}
		t = t.In(c.zone)
	}
	return t, c, nil
}

func (r *templateRenderer) calendarValue(call *calendarTemplate, scope []loopItem) (any, error) {
	t, c, err := r.calendarTime(call, scope)
	if err != nil {
		return nil, err
	}
	return formatCalendar(call, t, c)
}

func formatCalendar(call *calendarTemplate, t time.Time, c calendarConfig) (any, error) {
	if call.name == "truncateDate" {
		return t.Format("Mon Jan 02 15:04:05 MST 2006"), nil
	}
	if call.name == "dateFormat" && c.style != "" {
		c.format = c.locale.Pattern(c.style, c.clock)
	}
	switch c.format {
	case "":
		if c.preserveZone {
			// WireMock prints whole seconds here. Nested helpers retain precision.
			if _, offset := t.Zone(); offset%60 != 0 {
				t = t.UTC()
			}
			return t.Format(time.RFC3339), nil
		}
		return t.Truncate(time.Millisecond).Format(time.RFC3339Nano), nil
	case "epoch":
		return json.Number(strconv.FormatInt(t.UnixMilli(), 10)), nil
	case "unix":
		return json.Number(strconv.FormatInt(t.Unix(), 10)), nil
	default:
		return models.FormatTemplateDateLocale(t, c.format, c.locale)
	}
}

func (r *templateRenderer) dateArgument(part templatePart, scope []loopItem, parser models.TemplateDateParser) (time.Time, bool, error) {
	v, err := r.operandValue(part, scope)
	if err != nil {
		return time.Time{}, false, err
	}
	if values, ok := v.([]any); ok && len(values) == 1 {
		v = values[0]
	}
	var input string
	switch value := v.(type) {
	case string:
		input = value
	case json.Number:
		input = value.String()
	default:
		return time.Time{}, false, errors.New("date argument requires a single date or timestamp")
	}
	return parser.ParseWithZone(input)
}
