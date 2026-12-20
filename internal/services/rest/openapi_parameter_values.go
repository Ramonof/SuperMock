package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"SuperStub/internal/domain/models"
	"golang.org/x/net/http/httpguts"
)

// Object keys and values are stored in alternating positions. Sorting keys
// keeps imports deterministic even when examples come from JSON maps.
type parameterValue struct {
	kind  byte
	items []string
}

func readParameterValue(raw json.RawMessage) (parameterValue, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return parameterValue{}, err
	}
	scalar := func(item any) (string, error) {
		switch x := item.(type) {
		case string:
			return x, nil
		case json.Number:
			return x.String(), nil
		case bool:
			if x {
				return "true", nil
			}
			return "false", nil
		default:
			return "", errors.New("expected a string, number or boolean in a flat OpenAPI parameter")
		}
	}
	var result parameterValue
	switch val := v.(type) {
	case []any:
		result.kind = '['
		for _, item := range val {
			text, err := scalar(item)
			if err != nil {
				return result, err
			}
			result.items = append(result.items, text)
		}
	case map[string]any:
		result.kind = '{'
		for _, key := range slices.Sorted(maps.Keys(val)) {
			text, err := scalar(val[key])
			if err != nil {
				return result, err
			}
			result.items = append(result.items, key, text)
		}
	default:
		text, err := scalar(val)
		if err != nil {
			return result, err
		}
		result.kind = 's'
		result.items = []string{text}
	}
	return result, nil
}

func serializeHeaderParameter(p *importParameter, raw json.RawMessage) (string, error) {
	if !httpguts.ValidHeaderFieldName(p.Name) {
		return "", errors.New("invalid HTTP header name")
	}
	if p.Style != "" && p.Style != "simple" {
		return "", fmt.Errorf("unsupported header style %q", p.Style)
	}
	value, err := readParameterValue(raw)
	if err != nil {
		return "", err
	}
	items := value.items
	if value.kind == '{' && p.Explode != nil && *p.Explode {
		items = make([]string, 0, len(value.items)/2)
		for i := 0; i < len(value.items); i += 2 {
			items = append(items, value.items[i]+"="+value.items[i+1])
		}
	}
	result := strings.Join(items, ",")
	if !httpguts.ValidHeaderFieldValue(result) {
		return "", errors.New("invalid HTTP header value")
	}
	return result, nil
}

func serializeCookieParameter(p *importParameter, raw json.RawMessage) (string, error) {
	if p.Style != "" && p.Style != "form" {
		return "", fmt.Errorf("unsupported cookie style %q", p.Style)
	}
	value, err := readParameterValue(raw)
	if err != nil {
		return "", err
	}
	if value.kind != 's' {
		// Match the contract validator's single-cookie decoding. Exploded
		// collections have no portable representation in a Cookie header.
		if p.Explode == nil || *p.Explode {
			return "", errors.New("cookie collections require explode: false")
		}
		for _, item := range value.items {
			if strings.Contains(item, ",") {
				return "", errors.New("ambiguous comma in cookie collection")
			}
		}
	}
	cookie := http.Cookie{Name: p.Name, Value: strings.Join(value.items, ",")}
	if err := cookie.Valid(); err != nil {
		return "", err
	}
	return cookie.Value, nil
}

type exampleQuery struct {
	single map[string]string
	multi  map[string]models.StringMatcher
}

func (q exampleQuery) add(key string, values []string, repeated bool) error {
	if _, ok := q.single[key]; ok {
		return fmt.Errorf("duplicate serialized query key %q", key)
	}
	if _, ok := q.multi[key]; ok {
		return fmt.Errorf("duplicate serialized query key %q", key)
	}
	if !repeated {
		q.single[key] = values[0]
		return nil
	}
	if len(values) == 0 {
		values = []string{""}
	}
	if len(values) > 255 {
		return errors.New("an exploded query array exceeds the matcher limit of 255 values")
	}
	// hasExactly ignores order but retains multiplicity. Canonicalize the
	// matcher so that indistinguishable generated routes are detected.
	rules := make([]models.StringMatcher, 0, len(values))
	for _, v := range slices.Sorted(slices.Values(values)) {
		rules = append(rules, models.StringMatcher{EqualTo: &v})
	}
	q.multi[key] = models.StringMatcher{HasExactly: rules}
	return nil
}

func (q exampleQuery) addParameter(p *importParameter, raw json.RawMessage) error {
	value, err := readParameterValue(raw)
	if err != nil {
		return err
	}
	style := p.Style
	if style == "" {
		style = "form"
	}
	explode := style == "form"
	if p.Explode != nil {
		explode = *p.Explode
	}
	separator := ","
	switch style {
	case "form":
	case "spaceDelimited", "pipeDelimited":
		if explode || value.kind == 's' {
			return fmt.Errorf("%s requires a non-exploded array or object", style)
		}
		if style == "pipeDelimited" {
			separator = "|"
		} else {
			separator = " "
		}
	case "deepObject":
		if !explode || value.kind != '{' {
			return errors.New("deepObject requires an exploded object")
		}
	default:
		return fmt.Errorf("unsupported query style %q", style)
	}
	if explode && value.kind == '{' {
		if len(value.items) == 0 {
			return errors.New("an empty exploded object has no query keys")
		}
		for i := 0; i < len(value.items); i += 2 {
			key := value.items[i]
			if style == "deepObject" {
				key = p.Name + "[" + key + "]"
			}
			if err := q.add(key, value.items[i+1:i+2], false); err != nil {
				return err
			}
		}
		return nil
	}
	if explode && value.kind == '[' {
		return q.add(p.Name, value.items, true)
	}
	return q.add(p.Name, []string{strings.Join(value.items, separator)}, false)
}
