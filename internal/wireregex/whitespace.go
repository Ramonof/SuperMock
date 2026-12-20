// Package wireregex adapts WireMock's Java whitespace escapes to Go's
// linear-time regexp engine. It does not evaluate Java code.
package wireregex

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
)

const (
	horizontal = `\t \xA0\x{1680}\x{180E}\x{2000}-\x{200A}\x{202F}\x{205F}\x{3000}`
	vertical   = `\x0A-\x0D\x85\x{2028}\x{2029}`
	whitespace = `\x09-\x0D `
)

// A negated class cannot be nested inside a union like [a\H]. Generate
// the complementary ranges once rather than changing the outer negation.
func complement(ranges string) string {
	class, err := syntax.Parse("[^"+ranges+"]", syntax.Perl)
	if err != nil {
		panic(err)
	}
	var out strings.Builder
	for i := 0; i < len(class.Rune); i += 2 {
		fmt.Fprintf(&out, `\x{%X}`, class.Rune[i])
		if class.Rune[i+1] != class.Rune[i] {
			fmt.Fprintf(&out, `-\x{%X}`, class.Rune[i+1])
		}
	}
	return out.String()
}

var spaces = map[byte]string{
	'h': horizontal, 'H': complement(horizontal),
	'v': vertical, 'V': complement(vertical),
	's': whitespace, 'S': complement(whitespace),
}

func Compile(expr string) (*regexp.Regexp, error) {
	if !strings.Contains(expr, `\`) {
		return regexp.Compile(expr)
	}
	var out strings.Builder
	start, first, dash := 0, -1, -1
	for i := 0; i < len(expr); i++ {
		switch expr[i] {
		case '[':
			if first < 0 {
				first = i + 1
				if first < len(expr) && expr[first] == '^' {
					first++
				}
			} else if strings.HasPrefix(expr[i:], "[:") {
				// POSIX classes have their own closing bracket.
				// Bound the scan even on a malformed string of nested openers.
				if end := strings.Index(expr[i+2:min(len(expr), i+18)], ":]"); end >= 0 {
					i += end + 3
				}
			}
			continue
		case '-':
			dash = i
			continue
		case ']':
			if i > first {
				first = -1
			}
			continue
		case '\\':
			if i+1 == len(expr) {
				continue
			}
		default:
			continue
		}
		i++
		code := expr[i]
		if code == 'Q' && first < 0 {
			end := strings.Index(expr[i+1:], `\E`)
			if end < 0 {
				break
			}
			i += end + 2
			continue
		}
		ranges, ok := spaces[code]
		if !ok && code != 'R' {
			continue
		}
		if first >= 0 && code == 'R' {
			return nil, errors.New("line break sequence is not a character class")
		}
		out.WriteString(expr[start : i-1])
		switch {
		case code == 'R':
			out.WriteString(`(?:\r\n|[` + vertical + `])`)
		case first < 0:
			out.WriteString("[" + ranges + "]")
		default:
			// A Java whitespace class is a set, not the endpoint of a range.
			// Java allows \v here as the single vertical tab character.
			endpoint := dash == i-2 && dash > first
			beforeDash := i+2 < len(expr) && expr[i+1] == '-' && expr[i+2] != ']'
			if code == 'v' && (endpoint || beforeDash) {
				out.WriteString(`\x0B`)
			} else if endpoint {
				return nil, errors.New("invalid character class range")
			} else {
				out.WriteString(ranges)
				if beforeDash {
					out.WriteString(`\-`)
					i++
				}
			}
		}
		start = i + 1
		if out.Len()-start > 1<<20 {
			return nil, errors.New("regular expression expansion exceeds 1 MiB")
		}
	}
	if start == 0 {
		return regexp.Compile(expr)
	}
	out.WriteString(expr[start:])
	return regexp.Compile(out.String())
}
