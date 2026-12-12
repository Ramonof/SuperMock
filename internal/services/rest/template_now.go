package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"SuperStub/internal/domain/models"
)

type nowConfig struct {
	zone   *time.Location
	offset models.DateAdjustment
	format string
}
type nowTemplate struct {
	base    nowConfig
	dynamic map[string]templatePart
}

func (c *nowConfig) set(key string, value any) error {
	text, ok := value.(string)
	if !ok || text == "" {
		return fmt.Errorf("now %s requires a non-empty string", key)
	}
	switch key {
	case "timezone":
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
		if text != "epoch" && text != "unix" {
			if _, err := models.FormatTemplateDate(time.Time{}, text); err != nil {
				return err
			}
		}
		c.format = text
	}
	return nil
}

func nowStart(source, close string) (string, bool) {
	rest, ok := strings.CutPrefix(strings.TrimLeft(source, " \t\r\n"), "now")
	if !ok {
		return "", false
	}
	if strings.HasPrefix(rest, close) {
		return rest, true
	}
	args := strings.TrimLeft(rest, " \t\r\n")
	return args, args != rest
}

func (p *templateParser) parseNow(args, close string, depth int) (*nowTemplate, string, error) {
	call := &nowTemplate{base: nowConfig{zone: time.UTC}}
	seen := map[string]bool{}
	for {
		if tail, ok := strings.CutPrefix(args, close); ok {
			return call, tail, nil
		}
		key, arg, ok := strings.Cut(args, "=")
		if !ok || key != "format" && key != "offset" && key != "timezone" {
			return nil, "", errors.New("invalid now option")
		}
		if seen[key] {
			return nil, "", fmt.Errorf("duplicate now option %s", key)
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
			if err := call.base.set(key, part.constant); err != nil {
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
			return nil, "", errors.New("expected a space between now options")
		}
	}
}

func (r *templateRenderer) currentDate(call *nowTemplate, scope []loopItem) (any, error) {
	if r.instant.IsZero() {
		r.instant = time.Now().UTC()
	}
	c := call.base
	for key, part := range call.dynamic {
		v, err := r.operandValue(part, scope)
		if err != nil {
			return nil, err
		}
		if err := c.set(key, v); err != nil {
			return nil, err
		}
	}
	t := c.offset.Apply(r.instant.In(c.zone))
	switch c.format {
	case "":
		return t.Truncate(time.Millisecond).Format(time.RFC3339Nano), nil
	case "epoch":
		return json.Number(strconv.FormatInt(t.UnixMilli(), 10)), nil
	case "unix":
		return json.Number(strconv.FormatInt(t.Unix(), 10)), nil
	default:
		return models.FormatTemplateDate(t, c.format)
	}
}
