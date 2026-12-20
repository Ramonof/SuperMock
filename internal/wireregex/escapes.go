package wireregex

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// A Java \u escape represents one UTF-16 code unit. Combine adjacent
// surrogate escapes before applying quantifiers or building class ranges.
func unicodeEscape(s string) (rune, int, error) {
	unit := func(s string) (rune, bool) {
		if len(s) < 6 || !strings.HasPrefix(s, `\u`) {
			return 0, false
		}
		v, err := strconv.ParseUint(s[2:6], 16, 16)
		return rune(v), err == nil
	}
	r, ok := unit(s)
	if !ok {
		return 0, 0, errors.New("expected four hexadecimal digits after \\u")
	}
	if !utf16.IsSurrogate(r) {
		return r, 6, nil
	}
	low, ok := unit(s[6:])
	if ok {
		if pair := utf16.DecodeRune(r, low); pair != utf8.RuneError {
			return pair, 12, nil
		}
	}
	return 0, 0, errors.New("unpaired UTF-16 surrogate in regular expression")
}

// Emit hexadecimal RE2 escapes rather than raw characters. A Java escape
// for a dot, bracket or backslash must remain literal in every context.
func expandEscapes(expr string) (string, error) {
	flags := strings.Contains(expr, "(?") && strings.ContainsAny(expr, "uU")
	if !flags && !strings.Contains(expr, `\`) {
		return expr, nil
	}
	var out strings.Builder
	var mode unicodeMode
	start := 0
	for i := 0; i+1 < len(expr); {
		if expr[i] != '\\' {
			if flags {
				if replacement, size := mode.token(expr, i); size > 0 {
					out.WriteString(expr[start:i])
					out.WriteString(replacement)
					i += size
					start = i
					continue
				}
			}
			i++
			continue
		}
		var r rune
		var set string
		n := 2
		switch expr[i+1] {
		case 'Q':
			end := strings.Index(expr[i+2:], `\E`)
			if end < 0 {
				i = len(expr)
			} else {
				i += end + 4
			}
			continue
		case 'p', 'P':
			set, n = readProperty(expr[i:], mode.enabled)
			if n == 0 {
				i += 2
				continue
			}
		case 'b', 'B':
			if !mode.enabled || mode.brackets != 0 {
				i += 2
				continue
			}
			// Mark just this assertion for boundaryProgram. RE2's U flag
			// cannot affect the greediness of a zero-width assertion.
			set = "(?U:" + expr[i:i+2] + ")"
		case 'd', 'D', 's', 'S', 'w', 'W':
			if !mode.enabled {
				i += 2
				continue
			}
			set = unicodeClass(expr[i+1])
		case 'u':
			var err error
			r, n, err = unicodeEscape(expr[i:])
			if err != nil {
				return "", err
			}
		case 'e':
			r = 0x1b
		case 'c':
			c, size := utf8.DecodeRuneInString(expr[i+2:])
			if size == 0 || c > 0xffff || c == utf8.RuneError && size == 1 {
				return "", errors.New("expected one control escape character")
			}
			r = c ^ 0x40
			n += size
		default:
			i += 2
			continue
		}
		out.WriteString(expr[start:i])
		if set != "" {
			out.WriteString(set)
		} else {
			out.WriteString(`\x{`)
			out.WriteString(strconv.FormatInt(int64(r), 16))
			out.WriteByte('}')
		}
		i += n
		start = i
		if out.Len()-start > 1<<20 {
			return "", errors.New("regular expression expansion exceeds 1 MiB")
		}
	}
	if start == 0 {
		return expr, nil
	}
	out.WriteString(expr[start:])
	return out.String(), nil
}
