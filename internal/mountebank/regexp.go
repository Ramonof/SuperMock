// Package mountebank translates HTTP imposter predicates into request checks.
package mountebank

import (
	"errors"
	"regexp"
	"strings"
)

// SearchPattern adapts the search semantics of RegExp.test to a matcher
// that requires a full value. Only the surrounding wildcards span lines.
func SearchPattern(source string, sensitive bool) (string, error) {
	pattern, err := predicatePattern(source, sensitive)
	if err != nil {
		return "", err
	}
	return "(?s:.*)" + pattern + "(?s:.*)", nil
}

// Keep the unwrapped expression for global substitutions with except.
func predicatePattern(source string, sensitive bool) (string, error) {
	var b strings.Builder
	class := false
	for i := 0; i < len(source); i++ {
		switch source[i] {
		case '\\':
			if i+1 == len(source) {
				return "", errors.New("unfinished regular expression escape")
			}
			i++
			// Do not misinterpret backreferences as octal escapes, or accept
			// engine-specific anchors and character classes with different meanings.
			if strings.ContainsRune("123456789AZzQEPp", rune(source[i])) {
				return "", errors.New("unsupported Mountebank regular expression escape")
			}
			b.WriteByte('\\')
			b.WriteByte(source[i])
			continue
		case '(':
			if !class && strings.HasPrefix(source[i:], "(?") && !strings.HasPrefix(source[i:], "(?:") {
				return "", errors.New("unsupported Mountebank regular expression group")
			}
		case '[':
			class = true
		case ']':
			class = false
		case '.':
			if !class {
				b.WriteString("[^\\r\\n\u2028\u2029]")
				continue
			}
		}
		b.WriteByte(source[i])
	}
	// Validate before wrapping, so unmatched parentheses cannot close our group.
	if _, err := regexp.Compile(b.String()); err != nil {
		return "", err
	}
	flags := ""
	if !sensitive {
		flags = "i"
	}
	return "(?" + flags + ":" + b.String() + ")", nil
}
