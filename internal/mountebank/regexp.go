// Package mountebank translates HTTP imposter predicates into request checks.
package mountebank

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"SuperStub/internal/wireregex"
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

// ECMAScript WhiteSpace + LineTerminator. RE2's \s only covers ASCII.
// Keep both forms as ranges for use inside larger character classes.
const jsSpace = `\x09-\x0d\x20\xa0\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`
const jsNonSpace = `\x00-\x08\x0e-\x1f\x21-\x9f\xa1-\x{167f}\x{1681}-\x{1fff}\x{200b}-\x{2027}\x{202a}-\x{202e}\x{2030}-\x{205e}\x{2060}-\x{2fff}\x{3001}-\x{fefe}\x{ff00}-\x{10ffff}`

// Keep the unwrapped expression for global substitutions with except.
func predicatePattern(source string, sensitive bool) (string, error) {
	var b strings.Builder
	class := false
	for i := 0; i < len(source); i++ {
		if b.Len()-i > 1<<20 {
			return "", errors.New("Mountebank regular expression expansion exceeds 1 MiB")
		}
		switch source[i] {
		case '\\':
			if i+1 == len(source) {
				return "", errors.New("unfinished regular expression escape")
			}
			i++
			switch source[i] {
			case 'u':
				r, width, err := wireregex.UnicodeEscape(source[i-1:])
				if err != nil {
					return "", err
				}
				// A literal dot, bracket or backslash must not become syntax.
				b.WriteString(`\x{` + strconv.FormatInt(int64(r), 16) + "}")
				i += width - 2
				continue
			case 's', 'S':
				if !class {
					b.WriteByte('[')
				}
				if source[i] == 's' {
					b.WriteString(jsSpace)
				} else {
					b.WriteString(jsNonSpace)
				}
				if !class {
					b.WriteByte(']')
				}
				continue
			case 'b':
				if class {
					b.WriteString(`\x08`)
					continue
				}
			case 'c':
				if i+1 == len(source) || (source[i+1]|32) < 'a' || (source[i+1]|32) > 'z' {
					return "", errors.New("expected an ASCII control letter")
				}
				i++
				b.WriteString(`\x{` + strconv.FormatUint(uint64(source[i]%32), 16) + "}")
				continue
			}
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
