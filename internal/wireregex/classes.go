package wireregex

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"
)

// Intersect sorted inclusive ranges, without enumerating Unicode code points.
func intersect(a, b []rune) []rune {
	var result []rune
	for len(a) > 0 && len(b) > 0 {
		if lo, hi := max(a[0], b[0]), min(a[1], b[1]); lo <= hi {
			result = append(result, lo, hi)
		}
		if a[1] < b[1] {
			a = a[2:]
		} else {
			b = b[2:]
		}
	}
	return result
}

func negate(a []rune) []rune {
	var result []rune
	var from rune
	for i := 0; i < len(a); i += 2 {
		if from < a[i] {
			result = append(result, from, a[i]-1)
		}
		from = a[i+1] + 1
	}
	if from <= unicode.MaxRune {
		result = append(result, from, unicode.MaxRune)
	}
	return result
}

// The regexp parser handles ranges, escapes, POSIX classes and Unicode
// categories. It may simplify a class to a literal, a dot or the empty set.
func parseRanges(body string, fold bool) ([]rune, error) {
	if body == "" {
		return nil, nil
	}
	// Negation belongs to the opening bracket, not to the right of &&.
	if body[0] == '^' {
		body = "\\" + body
	}
	expr, err := expandWhitespace("[" + body + "]")
	if err != nil {
		return nil, err
	}
	flags := syntax.Perl
	if fold {
		flags |= syntax.FoldCase
	}
	re, err := syntax.Parse(expr, flags)
	if err != nil {
		return nil, err
	}
	switch re.Op {
	case syntax.OpCharClass:
		return re.Rune, nil
	case syntax.OpNoMatch:
		return nil, nil
	case syntax.OpAnyChar:
		return []rune{0, unicode.MaxRune}, nil
	case syntax.OpAnyCharNotNL:
		return []rune{0, 9, 11, unicode.MaxRune}, nil
	case syntax.OpLiteral:
		if len(re.Rune) == 1 {
			r := re.Rune[0]
			spans := []rune{r, r}
			if re.Flags&syntax.FoldCase != 0 {
				for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
					spans = append(spans, next, next)
				}
				slices.Sort(spans)
			}
			return spans, nil
		}
	}
	return nil, errors.New("expected a single character class")
}

type classParser struct {
	expr   string
	pos    int
	budget int
	fold   bool
}

var errComplexClass = errors.New("regular expression character classes too complex")

// A class is a sequence of unions separated by &&. A nested class contributes
// its ranges to the surrounding union. A leading ^ negates the final result.
func (p *classParser) class(depth int) (string, error) {
	if depth > 64 {
		return "", errComplexClass
	}
	open := p.pos
	p.pos++
	negative := p.pos < len(p.expr) && p.expr[p.pos] == '^'
	if negative {
		p.pos++
	}
	first := p.pos
	if p.pos < len(p.expr) && p.expr[p.pos] == ']' {
		p.pos++
	}
	start := first
	var union strings.Builder
	var result []rune
	var changed, haveResult, child bool
	for p.pos < len(p.expr) {
		switch p.expr[p.pos] {
		case '\\':
			if strings.HasPrefix(p.expr[p.pos:], `\Q`) {
				end := strings.Index(p.expr[p.pos+2:], `\E`)
				if end < 0 {
					return "", errors.New("unterminated literal in character class")
				}
				union.WriteString(p.expr[start:p.pos])
				for _, r := range p.expr[p.pos+2 : p.pos+2+end] {
					fmt.Fprintf(&union, `\x{%X}`, r)
					if union.Len() > p.budget {
						return "", errComplexClass
					}
				}
				p.pos += end + 4
				start = p.pos
				changed = true
			} else {
				p.pos += 2
			}
			continue
		case '-':
			// A nested set cannot serve as an endpoint of a range.
			if strings.HasPrefix(p.expr[p.pos:], "-[") || child && p.pos == start {
				union.WriteString(p.expr[start:p.pos])
				union.WriteString(`\-`)
				p.pos++
				start = p.pos
			} else {
				p.pos++
			}
			continue
		case '[':
			if strings.HasPrefix(p.expr[p.pos:], "[:") {
				if end := strings.Index(p.expr[p.pos+2:min(len(p.expr), p.pos+18)], ":]"); end >= 0 {
					p.pos += end + 4
					continue
				}
			}
			// Preserve the existing RE2 idiom for a literal left bracket.
			if p.pos == first && strings.HasPrefix(p.expr[p.pos:], "[]") {
				p.pos++
				continue
			}
			union.WriteString(p.expr[start:p.pos])
			nested, err := p.class(depth + 1)
			if err != nil {
				return "", err
			}
			union.WriteString(nested)
			changed, child = true, true
			start = p.pos
			continue
		case '&':
			if !strings.HasPrefix(p.expr[p.pos:], "&&") {
				p.pos++
				continue
			}
			changed = true
		case ']':
			if depth == 0 && !changed {
				p.pos++
				return p.expr[open:p.pos], nil
			}
		default:
			p.pos++
			continue
		}
		union.WriteString(p.expr[start:p.pos])
		if union.Len() > 0 || child {
			p.budget -= union.Len() + 1
			if p.budget < 0 {
				return "", errComplexClass
			}
			ranges, err := parseRanges(union.String(), p.fold)
			if err != nil {
				return "", err
			}
			p.budget -= len(ranges)
			if p.budget < 0 {
				return "", errComplexClass
			}
			if haveResult {
				result = intersect(result, ranges)
			} else {
				result = ranges
				haveResult = true
			}
			union.Reset()
			child = false
		}
		if p.expr[p.pos] == ']' {
			p.pos++
			if !haveResult {
				return "", errors.New("empty character class intersection")
			}
			if negative {
				result = negate(result)
			}
			body := encodeRanges(result)
			p.budget -= len(body)
			if p.budget < 0 {
				return "", errComplexClass
			}
			if depth > 0 {
				return body, nil
			}
			if body == "" {
				return `[^\x00-\x{10FFFF}]`, nil
			}
			return "[" + body + "]", nil
		}
		p.pos += 2
		start = p.pos
	}
	return "", errors.New("unclosed character class")
}

var inlineFlags = regexp.MustCompile(`^\(\?([imsU]*)(?:-([imsU]+))?([:)])`)

// Track group-local case folding so subtraction takes place after folding
// each operand. Leave simple classes and capture groups to regexp.Compile.
func reduceClasses(expr string) (string, error) {
	if !strings.Contains(expr, "[") {
		return expr, nil
	}
	p := classParser{expr: expr, budget: 1 << 20}
	var out strings.Builder
	var stack []bool
	start := 0
	for p.pos < len(expr) {
		switch expr[p.pos] {
		case '\\':
			if strings.HasPrefix(expr[p.pos:], `\Q`) {
				end := strings.Index(expr[p.pos+2:], `\E`)
				if end < 0 {
					p.pos = len(expr)
					continue
				}
				p.pos += end + 4
			} else {
				p.pos += 2
			}
		case '[':
			out.WriteString(expr[start:p.pos])
			class, err := p.class(0)
			if err != nil {
				return "", err
			}
			out.WriteString(class)
			start = p.pos
		case '(':
			prev := p.fold
			if m := inlineFlags.FindStringSubmatch(expr[p.pos:]); m != nil {
				if strings.Contains(m[1], "i") {
					p.fold = true
				}
				if strings.Contains(m[2], "i") {
					p.fold = false
				}
				p.pos += len(m[0])
				if m[3] == ")" {
					continue
				}
			} else {
				p.pos++
			}
			stack = append(stack, prev)
		case ')':
			if n := len(stack); n > 0 {
				p.fold = stack[n-1]
				stack = stack[:n-1]
			}
			p.pos++
		default:
			p.pos++
		}
	}
	out.WriteString(expr[start:])
	return out.String(), nil
}

func Compile(expr string) (*regexp.Regexp, error) {
	expr, err := expandEscapes(expr)
	if err != nil {
		return nil, err
	}
	expr, err = reduceClasses(expr)
	if err != nil {
		return nil, err
	}
	expr, err = expandWhitespace(expr)
	if err != nil {
		return nil, err
	}
	return regexp.Compile(expr)
}
