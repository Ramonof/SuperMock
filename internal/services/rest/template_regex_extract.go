package rest

import (
	"errors"
	"regexp"

	"SuperStub/internal/wireregex"
)

func (call *templateHelperCall) compileRegex(pattern string) (*regexp.Regexp, error) {
	if len(pattern) > 16384 {
		return nil, errors.New("regular expression exceeds 16 KiB")
	}
	if call.name == "matches" {
		pattern = `\A(?:` + pattern + `)\z`
	}
	return wireregex.Compile(pattern)
}

func (p *templateParser) prepareRegexHelper(call *templateHelperCall) error {
	if call.name == "matches" && len(call.args) != 2 {
		return errors.New("matches requires text and a pattern")
	}
	if call.name == "regexReplace" && len(call.args) != 3 {
		return errors.New("regexReplace requires text, a pattern and replacement text")
	}
	if len(call.args) != 2 && len(call.args) != 3 {
		return errors.New("regexExtract requires text, a pattern and an optional variable name")
	}
	if arg := call.args[1]; arg.field == "constant" {
		pattern, ok := arg.constant.(string)
		if !ok {
			return errors.New("regular expression must be a string")
		}
		var err error
		call.pattern, err = call.compileRegex(pattern)
		if err != nil {
			return err
		}
	}
	if call.name == "regexExtract" && len(call.args) == 3 {
		return p.declareVariable(call, call.args[2])
	}
	return nil
}

func (r *templateRenderer) regexInput(call *templateHelperCall, scope []loopItem) (string, *regexp.Regexp, error) {
	input, err := r.textArgument(call.args[0], scope)
	if err != nil {
		return "", nil, err
	}
	r.steps += 1 + len(input)/1024
	if r.steps > 65536 {
		return "", nil, errors.New("regular expression exceeds template work limit")
	}
	if call.pattern != nil {
		return input, call.pattern, nil
	}
	expression, err := r.textArgument(call.args[1], scope)
	if err != nil {
		return "", nil, err
	}
	pattern, err := call.compileRegex(expression)
	return input, pattern, err
}

func (r *templateRenderer) extractRegex(call *templateHelperCall, scope []loopItem) (any, error) {
	input, pattern, err := r.regexInput(call, scope)
	if err != nil {
		return nil, err
	}
	if call.assign == "" {
		if match := pattern.FindStringIndex(input); match != nil {
			return input[match[0]:match[1]], nil
		}
	} else if n := pattern.NumSubexp(); n > 0 {
		remaining := (65536 - r.steps) / n
		matches, err := templateRegexMatches(pattern, input, remaining)
		if err != nil {
			return nil, err
		}
		if len(matches) != 0 {
			r.steps += len(matches) * n
			values := make([]any, 0, len(matches)*n)
			for _, match := range matches {
				for i := 2; i < len(match); i += 2 {
					var value any
					if match[i] >= 0 {
						value = input[match[i]:match[i+1]]
					}
					values = append(values, value)
				}
			}
			return nil, r.bindVariable(call.assign, values, false)
		}
	}
	if part, ok := call.options["default"]; ok {
		value, err := r.operandValue(part, scope)
		if err != nil || value != nil {
			return value, err
		}
	}
	return nil, errors.New("regexExtract found no match or capture groups")
}
