package rest

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

func isEncodingHelper(name string) bool { return name == "base64" || name == "urlEncode" }

func isJSONEditBlock(name string) bool { return name == "jsonMerge" || name == "jsonArrayAdd" }

func textBlockStart(source string) (string, string) {
	rest, ok := strings.CutPrefix(strings.TrimLeft(source, " \t\r\n"), "#")
	if ok {
		if name, args := templateHelperStart(rest); isEncodingHelper(name) || name == "sign" || name == "hash" || name == "trim" || name == "stateContext" || name == "assign" || name == "parseJson" || name == "formatJson" || name == "formatXml" || isJSONEditBlock(name) {
			return name, args
		}
	}
	return "", ""
}

func (p *templateParser) parseTextBlock(name, args string, part *templatePart) error {
	if p.nesting >= 32 {
		return errors.New("template blocks exceed nesting limit")
	}
	call, rest, err := p.parseHelperArguments(name, args, "}}", 0, nil)
	if err != nil {
		return err
	}
	if name == "stateContext" {
		if len(call.args) != 1 {
			return errors.New("stateContext requires one context")
		}
	} else if name == "assign" {
		if len(call.args) != 1 {
			return errors.New("assign requires a variable name")
		}
	} else if name == "parseJson" {
		if len(call.args) > 1 {
			return errors.New("parseJson block accepts an optional variable name")
		}
	} else if isJSONEditBlock(name) {
		if len(call.args) != 1 {
			return fmt.Errorf("%s block requires one base document", name)
		}
	} else if len(call.args) != 0 {
		return fmt.Errorf("%s block takes its input from the body", name)
	}
	if name == "sign" {
		if err := validateSigningOptions(call); err != nil {
			return err
		}
	}
	if name == "hash" {
		if err := validateHashOptions(call); err != nil {
			return err
		}
	}
	p.source = rest
	p.nesting++
	body, stop, err := p.sequence()
	p.nesting--
	if err != nil {
		return err
	}
	if stop != "/"+name {
		return fmt.Errorf("missing /%s", name)
	}
	if name == "assign" || name == "parseJson" && len(call.args) == 1 {
		if err := p.declareVariable(call, call.args[0]); err != nil {
			return err
		}
	}
	if !isJSONEditBlock(name) && name != "stateContext" {
		call.args = nil
	}
	call.body = body
	part.field, part.helper, part.raw = name, call, true
	return nil
}

func booleanValue(v any) (bool, error) {
	switch v {
	case true, "true":
		return true, nil
	case false, "false":
		return false, nil
	}
	return false, errors.New("option must be true or false")
}

func (r *templateRenderer) booleanOption(call *templateHelperCall, key string, scope []loopItem, fallback bool) (bool, error) {
	part, ok := call.options[key]
	if !ok {
		return fallback, nil
	}
	v, err := r.operandValue(part, scope)
	if err != nil {
		return false, err
	}
	return booleanValue(v)
}

func (r *templateRenderer) helperText(call *templateHelperCall, scope []loopItem) (string, error) {
	if len(call.args) == 0 {
		return r.renderBlockText(call.body, scope)
	}
	return r.textArgument(call.args[0], scope)
}

func (r *templateRenderer) textArgument(arg templatePart, scope []loopItem) (string, error) {
	if arg.collection {
		s, _ := r.request.lookup(arg)
		return s, nil
	}
	v, err := r.operandValue(arg, scope)
	if err != nil {
		return "", err
	}
	return jsonTemplateText(v)
}

func (r *templateRenderer) renderBlockText(body []templatePart, scope []loopItem) (string, error) {
	var inner strings.Builder
	// Captured block text is independent of the surrounding JSON substitution state.
	outer := r.jsonOutput
	r.jsonOutput = nil
	defer func() { r.jsonOutput = outer }()
	err := r.write(&inner, body, scope, maxTemplateOutput)
	return inner.String(), err
}

func (r *templateRenderer) encodingValue(call *templateHelperCall, scope []loopItem, limit int) (string, error) {
	input, err := r.helperText(call, scope)
	if err != nil {
		return "", err
	}
	decode, err := r.booleanOption(call, "decode", scope, false)
	if err != nil {
		return "", err
	}
	if call.name == "urlEncode" {
		charset := "UTF-8"
		if part, ok := call.options["encoding"]; ok {
			charset, err = r.stringArgument(part, scope)
			if err != nil {
				return "", err
			}
		}
		return templateURL(input, charset, decode, limit)
	}
	padding, err := r.booleanOption(call, "padding", scope, true)
	if err != nil {
		return "", err
	}
	urlSafe, err := r.booleanOption(call, "urlSafe", scope, false)
	if err != nil {
		return "", err
	}
	enc := base64.StdEncoding
	if urlSafe {
		enc = base64.URLEncoding
	}
	if decode {
		// The Java decoder accepts unpadded input and rejects whitespace.
		if strings.ContainsAny(input, "\r\n") {
			return "", errors.New("invalid base64 input")
		}
		if !strings.HasSuffix(input, "=") {
			enc = enc.WithPadding(base64.NoPadding)
		}
		if enc.DecodedLen(len(input))-2 > limit {
			return "", errors.New("decoded value exceeds size limit")
		}
		data, err := enc.DecodeString(input)
		if err != nil {
			return "", err
		}
		result := strings.ToValidUTF8(string(data), "\uFFFD")
		if len(result) > limit {
			return "", errors.New("decoded value exceeds size limit")
		}
		return result, nil
	}
	if !padding {
		enc = enc.WithPadding(base64.NoPadding)
	}
	if enc.EncodedLen(len(input)) > limit {
		return "", errors.New("encoded value exceeds size limit")
	}
	return enc.EncodeToString([]byte(input)), nil
}
