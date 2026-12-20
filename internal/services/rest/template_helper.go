package rest

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"SuperStub/internal/wireregex"
)

type templateHelperCall struct {
	pattern *wireregex.Pattern
	name    string
	options map[string]templatePart
	args    []templatePart
	body    []templatePart
	assign  string
}

func templateHelperStart(source string) (string, string) {
	source = strings.TrimLeft(source, " \t\r\n")
	i := strings.IndexAny(source, " \t\r\n)}")
	if i < 0 {
		return "", ""
	}
	if _, ok := stringHelper(source[:i]); ok {
		return source[:i], strings.TrimLeft(source[i:], " \t\r\n")
	}
	switch source[:i] {
	case "sign", "x509Certificate", "jwt", "jwks", "hash", "trim", "matches", "regexReplace", "regexExtract", "numberFormat", "math", "stateContext", "listState", "state", "randomValue", "randomInt", "randomDecimal", "naughtyString", "pickRandom", "random", "join", "split", "arrayJoin", "array", "arrayAdd", "arrayRemove", "size", "range", "base64", "base64Inflate", "urlEncode", "formData", "assign", "val", "capitalize", "capitalizeFirst", "lower", "upper", "parseJson", "formatJson", "formatXml", "toJson", "jsonSort", "jsonMerge", "jsonArrayAdd", "jsonRemove":
		return source[:i], strings.TrimLeft(source[i:], " \t\r\n")
	}
	return "", ""
}

func (p *templateParser) parseTemplateHelper(name, args, close string, depth int) (*templateHelperCall, string, error) {
	if name == "assign" || name == "stateContext" || name == "hash" {
		return nil, "", fmt.Errorf("%s requires a block", name)
	}
	if name == "random" {
		return p.parseFaker(args, close, depth)
	}
	call, tail, err := p.parseHelperArguments(name, args, close, depth, nil)
	if err == nil && (name == "sign" || name == "x509Certificate") {
		if name == "sign" && len(call.args) != 1 || name == "x509Certificate" && len(call.args) != 0 {
			return nil, "", errors.New("invalid signing arguments")
		}
		err = validateSigningOptions(call)
	}
	if err == nil && name == "jwt" {
		err = validateJWTOptions(call)
	}
	if spec, ok := stringHelper(name); ok && err == nil {
		if slices.Contains(spec.options, "size") {
			if _, ok := call.options["size"]; !ok {
				return nil, "", fmt.Errorf("%s requires size", name)
			}
		}
		if len(call.args) < spec.minArgs || len(call.args) > spec.maxArgs {
			return nil, "", fmt.Errorf("invalid number of arguments for %s", name)
		}
	}
	if err == nil && isJSONEditBlock(name) && len(call.args) != 2 {
		return nil, "", fmt.Errorf("%s requires a document and a value", name)
	}
	if err == nil && name == "parseJson" {
		switch len(call.args) {
		case 1:
		case 2:
			err = p.declareVariable(call, call.args[1])
		default:
			return nil, "", errors.New("parseJson requires JSON text and an optional variable name")
		}
	}
	if err == nil && name == "val" {
		if len(call.args) != 1 {
			return nil, "", errors.New("val requires one value")
		}
		if call.args[0].field == "absentVariable" {
			_, or := call.options["or"]
			_, fallback := call.options["default"]
			if !or && !fallback {
				return nil, "", fmt.Errorf("unknown template variable %.120q", call.args[0].key)
			}
			call.args[0] = templatePart{field: "constant"}
		}
		if variable, ok := call.options["assign"]; ok {
			err = p.declareVariable(call, variable)
		}
	}
	if err == nil && (name == "regexExtract" || name == "regexReplace" || name == "matches") {
		err = p.prepareRegexHelper(call)
	}
	if err == nil && name == "formData" {
		err = p.formDeclaration(call)
	}
	if err == nil && (name == "trim" || name == "listState" || name == "state" || isEncodingHelper(name) || name == "base64Inflate" || name == "capitalize" || name == "capitalizeFirst" || name == "lower" || name == "upper" || name == "formatJson" || name == "formatXml" || name == "toJson") && len(call.args) != 1 {
		return nil, "", fmt.Errorf("%s requires one input", name)
	}
	return call, tail, err
}

func (p *templateParser) parseHelperArguments(name, args, close string, depth int, binding *loopBinding) (*templateHelperCall, string, error) {
	call := &templateHelperCall{name: name, options: map[string]templatePart{}}
	for {
		if binding != nil {
			if _, found := cutTemplateWord(args, "as"); found {
				aliases, _, ok := strings.Cut(args, close)
				matches := loopAlias.FindStringSubmatch(strings.TrimSpace(aliases))
				if !ok || matches == nil || matches[0] != strings.TrimSpace(aliases) || matches[2] != "" && matches[2] == matches[1] {
					return nil, "", errors.New("invalid arrayJoin block parameters")
				}
				binding.value, binding.key = matches[1], matches[2]
				args = args[len(aliases):]
			}
		}
		if tail, ok := strings.CutPrefix(args, close); ok {
			if (name == "jsonSort" || name == "jsonRemove") && len(call.args) != 2 {
				return nil, "", fmt.Errorf("%s requires a document and a path", name)
			}
			if name == "range" && len(call.args) != 2 {
				return nil, "", errors.New("range requires lower and upper bounds")
			}
			if name == "numberFormat" {
				if _, err := call.formatNumber(nil, nil); err != nil {
					return nil, "", err
				}
			}
			if name == "math" {
				if len(call.args) != 3 {
					return nil, "", errors.New("math requires a left operand, operator, and right operand")
				}
				if part := call.args[1]; part.field == "constant" && !validMathOperator(part.constant) {
					return nil, "", errors.New("unsupported math operator")
				}
			}
			if name == "size" && len(call.args) != 1 {
				return nil, "", errors.New("size requires one value")
			}
			if name == "arrayRemove" && len(call.args) != 1 {
				return nil, "", errors.New("arrayRemove requires exactly one array")
			}
			if name == "arrayAdd" && len(call.args) != 2 {
				return nil, "", errors.New("arrayAdd requires an array and a value")
			}
			if name == "split" && len(call.args) != 2 {
				return nil, "", errors.New("split requires a string and a delimiter")
			}
			if (name == "join" || name == "arrayJoin") && len(call.args) < 2 {
				return nil, "", errors.New("join requires values and a separator")
			}
			if name == "pickRandom" && len(call.args) == 0 {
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
		if !validHelperOption(name, key) {
			return nil, "", fmt.Errorf("invalid %s option", name)
		}
		if _, exists := call.options[key]; exists {
			return nil, "", fmt.Errorf("duplicate %s option %s", name, key)
		}
		p.count++
		if p.count > 4096 {
			return nil, "", errors.New("too many template expressions")
		}
		part, rest, err := p.parseOperand(value, depth+1, name == "val" && key == "")
		if err != nil {
			return nil, "", err
		}
		if name == "randomValue" && part.field == "constant" {
			cfg := defaultRandomString()
			if err := cfg.set(key, part.constant); err != nil {
				return nil, "", err
			}
		}
		if name == "pickRandom" && key == "count" && part.field == "constant" {
			if _, err := sampleCount(part.constant); err != nil {
				return nil, "", err
			}
		}
		if (name == "formatJson" || name == "formatXml") && key == "format" && part.field == "constant" {
			if _, err := templateFormatStyle(part.constant); err != nil {
				return nil, "", err
			}
		}
		if name != "jwt" && key == "position" && part.field == "constant" {
			if _, err := arrayPosition(part.constant, math.MaxInt32); err != nil {
				return nil, "", err
			}
		}
		if name != "jwt" && (key == "padding" || key == "urlSafe" || key == "decode" || key == "urlDecode" || key == "nested" || key == "fully" || key == "removeNulls" || key == "flatten") && part.field == "constant" {
			if _, err := booleanValue(part.constant); err != nil {
				return nil, "", err
			}
		}
		if key == "" {
			call.args = append(call.args, part)
		} else {
			call.options[key] = part
		}
		args = strings.TrimLeft(rest, " \t\r\n")
		if args == rest && !strings.HasPrefix(rest, close) {
			return nil, "", errors.New("expected whitespace between helper arguments")
		}
	}
}

func validHelperOption(name, key string) bool {
	if spec, ok := stringHelper(name); ok {
		return key == "" || slices.Contains(spec.options, key)
	}
	switch name {
	case "jwt":
		return key != "" && len(key) <= 256
	case "jwks":
		return false
	case "sign":
		return key == "" || key == "algorithm" || key == "encoding"
	case "x509Certificate":
		return key == "format"
	case "hash":
		return key == "algorithm" || key == "encoding"
	case "numberFormat":
		switch key {
		case "", "format", "locale", "roundingMode", "groupingUsed", "parseIntegerOnly", "maximumFractionDigits", "minimumFractionDigits", "maximumIntegerDigits", "minimumIntegerDigits":
			return true
		}
		return false
	case "trim", "matches", "regexReplace", "math", "listState", "stateContext":
		return key == ""
	case "regexExtract":
		return key == "" || key == "default"
	case "state":
		return key == "" || key == "context"
	case "capitalize":
		return key == "" || key == "fully"
	case "jsonSort":
		return key == "" || key == "order" || key == "nulls"
	case "jsonArrayAdd":
		return key == "" || key == "jsonPath" || key == "flatten" || key == "maxItems"
	case "jsonMerge":
		return key == "" || key == "removeNulls"
	case "val":
		return key == "" || key == "or" || key == "default" || key == "assign"
	case "formatXml", "formatJson":
		return key == "" || key == "format"
	case "formData":
		return key == "" || key == "urlDecode" || key == "nested" || key == "encoding"
	case "urlEncode":
		return key == "" || key == "decode" || key == "encoding"
	case "base64":
		return key == "" || key == "decode" || key == "padding" || key == "urlSafe"
	case "arrayAdd", "arrayRemove":
		return key == "" || key == "position"
	case "base64Inflate", "capitalizeFirst", "lower", "upper", "split", "array", "size", "range", "assign", "parseJson", "toJson", "jsonRemove":
		return key == ""
	case "naughtyString":
		return key == "category" || key == "index"
	case "randomValue":
		return key == "type" || key == "length" || key == "uppercase"
	case "join", "arrayJoin":
		return key == "" || key == "prefix" || key == "suffix"
	case "pickRandom":
		return key == "" || key == "count"
	default:
		return key == "lower" || key == "upper"
	}
}

func (r *templateRenderer) helperValue(call *templateHelperCall, scope []loopItem, limit int) (any, error) {
	if spec, ok := stringHelper(call.name); ok {
		return spec.evaluate(r, call, scope, limit)
	}
	if isEncodingHelper(call.name) {
		return r.encodingValue(call, scope, limit)
	}
	switch call.name {
	case "sign", "x509Certificate":
		return r.signingValue(call, scope)
	case "jwt", "jwks":
		return r.jwtValue(call, scope, limit)
	case "hash":
		return r.hashText(call, scope)
	case "base64Inflate":
		return r.inflateText(call, scope, limit)
	case "trim":
		value, err := r.helperText(call, scope)
		if err != nil {
			return nil, err
		}
		// Java String.trim() removes code points up to and including U+0020.
		return strings.TrimFunc(value, func(ch rune) bool { return ch <= ' ' }), nil
	case "matches":
		input, pattern, err := r.regexInput(call, scope)
		if err != nil {
			return nil, err
		}
		return pattern.MatchString(input), nil
	case "regexReplace":
		return r.replaceRegex(call, scope, limit)
	case "regexExtract":
		return r.extractRegex(call, scope)
	case "numberFormat":
		return call.formatNumber(r, scope)
	case "math":
		return r.arithmetic(call, scope)
	case "listState":
		return r.listStateHelper(call, scope, limit)
	case "state":
		return r.readStateHelper(call, scope)
	case "jsonRemove":
		return r.removeJSON(call, scope, limit)
	case "jsonArrayAdd":
		return r.addJSONItem(call, scope, limit)
	case "jsonMerge":
		return r.mergeJSON(call, scope, limit)
	case "jsonSort":
		return r.sortJSON(call, scope)
	case "toJson":
		part := call.args[0]
		v, err := r.operandValue(part, scope)
		if err != nil {
			return nil, err
		}
		if v == nil {
			return "", nil
		}
		if items, ok := v.([]any); ok && part.collection && len(items) == 1 {
			v = items[0]
		}
		return writeTemplateJSON(v, true, limit)
	case "formatXml":
		return r.formatXML(call, scope, limit)
	case "formatJson":
		return r.formatJSON(call, scope, limit)
	case "parseJson":
		return r.parseJSONValue(call, scope)
	case "capitalize", "capitalizeFirst", "lower", "upper":
		return r.changeCase(call, scope, limit)
	case "val":
		return r.templateVal(call, scope)
	case "assign":
		value, err := r.renderBlockText(call.body, scope)
		if err != nil {
			return nil, err
		}
		return nil, r.bindVariable(call.assign, value, false)
	case "formData":
		return r.formData(call, scope)
	case "range":
		return r.templateRange(call.args, scope)
	case "size":
		return r.templateSize(call.args[0], scope)
	case "arrayAdd", "arrayRemove":
		return r.editArray(call, scope)
	case "array":
		return r.templateArray(call.args, scope)
	case "split":
		return r.split(call, scope)
	case "join", "arrayJoin":
		return r.join(call, scope, limit)
	case "naughtyString":
		return r.naughtyString(call, scope, limit)
	default:
		return r.randomValue(call, scope, limit)
	}
}
