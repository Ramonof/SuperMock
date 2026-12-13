package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"SuperStub/internal/services/rest/numberlocale"
)

type numberFormatSettings struct {
	style, locale string
	options       numberlocale.Options
}

func (s *numberFormatSettings) set(key string, value any) error {
	switch key {
	case "format", "locale", "roundingMode":
		text, ok := value.(string)
		if !ok {
			return fmt.Errorf("numberFormat %s requires text", key)
		}
		switch key {
		case "format":
			s.style = text
		case "locale":
			s.locale = text
		case "roundingMode":
			s.options.Rounding = strings.ToLower(strings.TrimSpace(text))
		}
	case "groupingUsed", "parseIntegerOnly":
		b, err := booleanValue(value)
		if err != nil {
			return err
		}
		if key == "groupingUsed" {
			s.options.Grouping = &b
		}
	default:
		var text string
		switch v := value.(type) {
		case json.Number:
			text = v.String()
		case string:
			text = v
		}
		n, err := strconv.Atoi(text)
		if err != nil || n < 0 || n > numberlocale.MaxOptionDigits {
			return fmt.Errorf("invalid numberFormat %s", key)
		}
		switch key {
		case "maximumFractionDigits":
			s.options.MaxFraction = &n
		case "minimumFractionDigits":
			s.options.MinFraction = &n
		case "maximumIntegerDigits":
			s.options.MaxInteger = &n
		case "minimumIntegerDigits":
			s.options.MinInteger = &n
		default:
			return errors.New("unknown numberFormat option")
		}
	}
	return nil
}

// During validation only constants are available. Request-dependent values
// are resolved when the selected stub renders its response.
func (call *templateHelperCall) formatNumber(r *templateRenderer, scope []loopItem) (string, error) {
	if len(call.args) < 1 || len(call.args) > 3 {
		return "", errors.New("numberFormat requires a number and optional format and locale")
	}
	var s numberFormatSettings
	apply := func(key string, part templatePart) error {
		if part.field == "constant" {
			return s.set(key, part.constant)
		}
		if r == nil {
			return nil
		}
		v, err := r.operandValue(part, scope)
		if err != nil {
			return err
		}
		return s.set(key, v)
	}
	for key, part := range call.options {
		if err := apply(key, part); err != nil {
			return "", err
		}
	}
	for i, part := range call.args[1:] {
		key := "format"
		if i == 1 {
			key = "locale"
		}
		if err := apply(key, part); err != nil {
			return "", err
		}
	}
	input := "0"
	part := call.args[0]
	if r != nil || part.field == "constant" {
		v := part.constant
		if part.field != "constant" {
			var err error
			v, err = r.operandValue(part, scope)
			if err != nil {
				return "", err
			}
		}
		switch n := v.(type) {
		case string:
			input = n
		case json.Number:
			input = n.String()
		default:
			return "", errors.New("numberFormat requires a number")
		}
	}
	return numberlocale.Format(input, s.style, s.locale, s.options)
}
