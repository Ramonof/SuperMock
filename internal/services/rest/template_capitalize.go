package rest

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

func (r *templateRenderer) changeCase(call *templateHelperCall, scope []loopItem, limit int) (string, error) {
	input, err := r.helperText(call, scope)
	if err != nil {
		return "", err
	}
	work := 1 + len(input)/1024
	if work > 65536-r.steps {
		return "", errors.New("template capitalization work limit exceeded")
	}
	r.steps += work
	if call.name == "lower" || call.name == "upper" {
		casing := cases.Lower(language.Und)
		if call.name == "upper" {
			casing = cases.Upper(language.Und)
		}
		converted := casing.String(input)
		if len(converted) > limit {
			return "", errors.New("converted text exceeds size limit")
		}
		return converted, nil
	}
	fully, err := r.booleanOption(call, "fully", scope, false)
	if err != nil {
		return "", err
	}
	if fully {
		input = cases.Lower(language.Und).String(input)
	}
	var out strings.Builder
	start := true
	for _, ch := range input {
		space := javaWhitespace(ch)
		if start && !space {
			ch = unicode.ToTitle(ch)
		}
		start = space && call.name == "capitalize"
		if utf8.RuneLen(ch) > limit-out.Len() {
			return "", errors.New("capitalized value exceeds size limit")
		}
		out.WriteRune(ch)
	}
	return out.String(), nil
}

// Java Character.isWhitespace excludes nonbreaking spaces and includes ASCII separators.
func javaWhitespace(ch rune) bool {
	return unicode.IsSpace(ch) && ch != '\u00a0' && ch != '\u2007' && ch != '\u202f' && ch != '\u0085' || ch >= 0x1c && ch <= 0x1f
}
