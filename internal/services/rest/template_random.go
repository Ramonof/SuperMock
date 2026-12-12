package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

type randomTemplateCall struct {
	name    string
	options map[string]templatePart
	choices []templatePart
}

func randomHelperStart(source string) (string, string) {
	source = strings.TrimLeft(source, " \t\r\n")
	i := strings.IndexAny(source, " \t\r\n)}")
	if i < 0 {
		return "", ""
	}
	switch source[:i] {
	case "randomValue", "randomInt", "randomDecimal", "pickRandom", "random":
		return source[:i], strings.TrimLeft(source[i:], " \t\r\n")
	}
	return "", ""
}

func (p *templateParser) parseRandomHelper(name, args, close string, depth int) (*randomTemplateCall, string, error) {
	if name == "random" {
		return p.parseFaker(args, close, depth)
	}
	call := &randomTemplateCall{name: name, options: map[string]templatePart{}}
	for {
		if tail, ok := strings.CutPrefix(args, close); ok {
			if name == "pickRandom" && len(call.choices) == 0 {
				return nil, "", errors.New("pickRandom requires at least one value")
			}
			if name == "randomInt" || name == "randomDecimal" {
				if _, _, err := call.numberBounds(nil, nil); err != nil {
					return nil, "", err
				}
			}
			return call, tail, nil
		}
		key, value := "", args
		if i := strings.IndexAny(args, "= \t\r\n(){}[]'\""); i > 0 && args[i] == '=' {
			key, value = args[:i], args[i+1:]
		}
		if !validRandomOption(name, key) {
			return nil, "", fmt.Errorf("invalid %s option", name)
		}
		if _, exists := call.options[key]; exists {
			return nil, "", fmt.Errorf("duplicate %s option %s", name, key)
		}
		p.count++
		if p.count > 4096 {
			return nil, "", errors.New("too many template expressions")
		}
		part, rest, err := p.operand(value, depth+1)
		if err != nil {
			return nil, "", err
		}
		if name == "randomValue" && part.field == "constant" {
			cfg := defaultRandomString()
			if err := cfg.set(key, part.constant); err != nil {
				return nil, "", err
			}
		}
		if key == "count" && part.field == "constant" {
			if _, err := sampleCount(part.constant); err != nil {
				return nil, "", err
			}
		}
		if key == "" {
			call.choices = append(call.choices, part)
		} else {
			call.options[key] = part
		}
		args = strings.TrimLeft(rest, " \t\r\n")
		if args == rest && !strings.HasPrefix(rest, close) {
			return nil, "", errors.New("expected whitespace between random helper options")
		}
	}
}

func validRandomOption(name, key string) bool {
	switch name {
	case "randomValue":
		return key == "type" || key == "length" || key == "uppercase"
	case "pickRandom":
		return key == "" || key == "count"
	default:
		return key == "lower" || key == "upper"
	}
}

type randomStringSettings struct {
	kind      string
	length    int
	uppercase bool
}

func defaultRandomString() randomStringSettings {
	return randomStringSettings{kind: "ALPHANUMERIC", length: 36}
}

func (s *randomStringSettings) set(key string, value any) error {
	switch key {
	case "type":
		kind, ok := value.(string)
		if !ok {
			return errors.New("randomValue type must be a string")
		}
		s.kind = kind
	case "length":
		var text string
		switch v := value.(type) {
		case json.Number:
			text = v.String()
		case string:
			text = v
		}
		n, err := strconv.Atoi(text)
		if err != nil || n < 0 || n > maxTemplateOutput {
			return errors.New("randomValue length must be an integer between 0 and 4194304")
		}
		s.length = n
	case "uppercase":
		switch v := value.(type) {
		case bool:
			s.uppercase = v
		case string:
			if v != "true" && v != "false" {
				return errors.New("randomValue uppercase must be boolean")
			}
			s.uppercase = v == "true"
		default:
			return errors.New("randomValue uppercase must be boolean")
		}
	}
	return nil
}

func (r *templateRenderer) randomValue(call *randomTemplateCall, scope []loopItem, limit int) (any, error) {
	if call.name == "random" {
		return r.fakerValue(call.choices[0], scope, limit)
	}
	if call.name == "pickRandom" {
		return r.pickRandom(call, scope)
	}
	if call.name != "randomValue" {
		return r.randomNumber(call, scope)
	}
	cfg := defaultRandomString()
	for key, part := range call.options {
		value, err := r.operandValue(part, scope)
		if err != nil {
			return nil, err
		}
		if err := cfg.set(key, value); err != nil {
			return nil, err
		}
	}
	n := cfg.length
	if cfg.kind == "UUID" {
		n = 36
	}
	if n > limit || n > maxTemplateOutput-r.randomBytes {
		return nil, errors.New("generated template values exceed size limit")
	}
	r.randomBytes += n
	if cfg.kind == "UUID" {
		id := gofakeit.UUID()
		if cfg.uppercase {
			id = strings.ToUpper(id)
		}
		return id, nil
	}
	const letters = "abcdefghijklmnopqrstuvwxyz"
	const digits = "0123456789"
	var alphabet string
	switch cfg.kind {
	case "ALPHANUMERIC":
		alphabet = letters + digits
	case "ALPHABETIC":
		alphabet = letters
	case "NUMERIC":
		alphabet = digits
	case "HEXADECIMAL":
		alphabet = digits + "abcdef"
	case "ALPHANUMERIC_AND_SYMBOLS":
		alphabet = printableASCII[1 : len(printableASCII)-1]
	default:
		alphabet = printableASCII
	}
	if cfg.uppercase {
		alphabet = strings.ToUpper(alphabet)
	} else {
		alphabet = strings.ToLower(alphabet)
	}
	var result strings.Builder
	result.Grow(n)
	for range n {
		result.WriteByte(alphabet[rand.IntN(len(alphabet))])
	}
	return result.String(), nil
}

const printableASCII = " !\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`abcdefghijklmnopqrstuvwxyz{|}~"
