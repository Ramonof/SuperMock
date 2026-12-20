package rest

import (
	"errors"
	"strings"

	"SuperStub/internal/wireregex"
)

type regexReplacementPart struct {
	literal string
	group   int // -1 denotes literal text
}

// Java replacement strings read the longest existing group number after a dollar.
func regexReplacement(pattern *wireregex.Pattern, source string) ([]regexReplacementPart, error) {
	var parts []regexReplacementPart
	var namedGroups map[string]int
	var literal strings.Builder
	flush := func() {
		if literal.Len() > 0 {
			parts = append(parts, regexReplacementPart{literal: literal.String(), group: -1})
			literal.Reset()
		}
	}
	for i := 0; i < len(source); {
		ch := source[i]
		i++
		if ch == '\\' {
			if i == len(source) {
				return nil, errors.New("incomplete regexReplace escape")
			}
			literal.WriteByte(source[i])
			i++
			continue
		}
		if ch != '$' {
			literal.WriteByte(ch)
			continue
		}
		flush()
		group := -1
		if i < len(source) && source[i] == '{' {
			name, _, ok := strings.Cut(source[i+1:], "}")
			if ok && name != "" {
				if namedGroups == nil {
					namedGroups = make(map[string]int)
					for index, key := range pattern.SubexpNames() {
						if key != "" && namedGroups[key] == 0 {
							namedGroups[key] = index
						}
					}
				}
				if index, found := namedGroups[name]; found {
					group = index
				}
				i += len(name) + 2
			}
		} else if i < len(source) && source[i] >= '0' && source[i] <= '9' {
			group = int(source[i] - '0')
			i++
			for i < len(source) && source[i] >= '0' && source[i] <= '9' {
				next := group*10 + int(source[i]-'0')
				if next > pattern.NumSubexp() {
					break
				}
				group = next
				i++
			}
		}
		if group < 0 || group > pattern.NumSubexp() {
			return nil, errors.New("invalid regexReplace group reference")
		}
		if len(parts) >= 65536 {
			return nil, errors.New("too many regexReplace references")
		}
		parts = append(parts, regexReplacementPart{group: group})
	}
	flush()
	return parts, nil
}

func (r *templateRenderer) replaceRegex(call *templateHelperCall, scope []loopItem, limit int) (string, error) {
	input, pattern, err := r.regexInput(call, scope)
	if err != nil {
		return "", err
	}
	replacement, err := r.textArgument(call.args[2], scope)
	if err != nil {
		return "", err
	}
	cost := 1 + pattern.NumSubexp()
	remaining := (65536 - r.steps) / cost
	matches, err := pattern.FindAll(input, remaining)
	if err != nil {
		return "", err
	}
	if len(matches) == 0 {
		if len(input) > limit {
			return "", errors.New("regexReplace output exceeds size limit")
		}
		return input, nil
	}
	parts, err := regexReplacement(pattern, replacement)
	if err != nil {
		return "", err
	}
	cost += len(parts)
	if len(matches) > (65536-r.steps)/cost {
		return "", errors.New("regexReplace exceeds template work limit")
	}
	r.steps += len(matches) * cost
	out := joinOutput{limit: limit}
	last := 0
	for _, m := range matches {
		out.appendText(input[last:m[0]])
		for _, part := range parts {
			if part.group < 0 {
				out.appendText(part.literal)
			} else if start := m[2*part.group]; start >= 0 {
				out.appendText(input[start:m[2*part.group+1]])
			}
			if out.err != nil {
				return "", out.err
			}
		}
		last = m[1]
	}
	out.appendText(input[last:])
	return out.String(), out.err
}
