package numberlocale

import (
	"errors"
	"strings"
)

type affixes struct{ prefix, suffix string }
type pattern struct {
	positive, negative                                             affixes
	minInt, maxInt, minFrac, maxFrac, group, shift, exponentDigits int
	forcePoint, money                                              bool
}

var errPattern = errors.New("invalid decimal format pattern")

// Decode apostrophe escapes before interpreting symbols. Quoted pattern
// characters can then appear anywhere in a prefix or suffix.
type token struct {
	char    rune
	literal bool
}

func tokenize(source string) ([][]token, error) {
	if source == "" || len(source) > 1024 {
		return nil, errPattern
	}
	parts := [][]token{nil}
	quoted := false
	chars := []rune(source)
	for i := 0; i < len(chars); i++ {
		c := chars[i]
		if c == '\'' {
			if i+1 == len(chars) || chars[i+1] != '\'' {
				quoted = !quoted
				continue
			}
			i++
			parts[len(parts)-1] = append(parts[len(parts)-1], token{c, true})
		} else if !quoted && c == ';' {
			if len(parts) == 2 {
				return nil, errPattern
			}
			parts = append(parts, nil)
		} else {
			parts[len(parts)-1] = append(parts[len(parts)-1], token{c, quoted})
		}
	}
	if quoted {
		return nil, errPattern
	}
	return parts, nil
}

func (s *symbols) affix(ts []token, p *pattern) (string, error) {
	var out strings.Builder
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		if !t.literal {
			switch t.char {
			case '0', '#', ',', '.':
				return "", errPattern
			case '%', '‰':
				if p.shift != 0 {
					return "", errPattern
				}
				if t.char == '%' {
					p.shift = 2
					out.WriteString(s.percent)
				} else {
					p.shift = 3
					out.WriteString(s.permille)
				}
				continue
			case '¤':
				p.money = true
				if i+1 < len(ts) && ts[i+1] == t {
					i++
					out.WriteString(s.iso)
				} else {
					out.WriteString(s.currency)
				}
				continue
			case '-':
				out.WriteString(s.minus)
				continue
			}
		}
		out.WriteRune(t.char)
	}
	return out.String(), nil
}

func (s *symbols) subpattern(ts []token) (pattern, error) {
	p := pattern{maxInt: maxDigits}
	start := 0
	for start < len(ts) && (ts[start].literal || !strings.ContainsRune("#0.,", ts[start].char)) {
		start++
	}
	end := start
	var skeleton strings.Builder
	for end < len(ts) && !ts[end].literal && strings.ContainsRune("#0.,E", ts[end].char) {
		skeleton.WriteRune(ts[end].char)
		end++
	}
	if start == end {
		return p, errPattern
	}
	mantissa, exp, scientific := strings.Cut(skeleton.String(), "E")
	if scientific {
		if exp == "" || strings.Trim(exp, "0") != "" {
			return p, errPattern
		}
		p.exponentDigits = len(exp)
	}
	whole, frac, point := strings.Cut(mantissa, ".")
	if i := strings.LastIndexByte(whole, ','); i >= 0 {
		p.group = len(whole) - 1 - i
		if p.group == 0 {
			return p, errPattern
		}
		whole = strings.ReplaceAll(whole, ",", "")
	}
	if len(whole)+len(frac) == 0 || strings.TrimLeft(strings.TrimLeft(whole, "#"), "0") != "" ||
		strings.TrimLeft(strings.TrimLeft(frac, "0"), "#") != "" {
		return p, errPattern
	}
	p.minInt = strings.Count(whole, "0")
	p.maxFrac = len(frac)
	p.minFrac = strings.Count(frac, "0")
	p.forcePoint = point && (frac == "" || whole == "")
	if scientific {
		p.maxInt = len(whole)
	}
	if !scientific && p.minInt+p.minFrac == 0 {
		if whole == "" {
			p.minFrac = 1
		} else {
			p.minInt = 1
		}
	}
	var err error
	p.positive.prefix, err = s.affix(ts[:start], &p)
	if err == nil {
		p.positive.suffix, err = s.affix(ts[end:], &p)
	}
	return p, err
}

func (s *symbols) pattern(source string) (pattern, error) {
	parts, err := tokenize(source)
	if err != nil {
		return pattern{}, err
	}
	p, err := s.subpattern(parts[0])
	if err != nil {
		return p, err
	}
	p.negative = affixes{s.minus + p.positive.prefix, p.positive.suffix}
	if len(parts) == 2 && len(parts[1]) > 0 {
		neg, err := s.subpattern(parts[1])
		if err != nil {
			return p, err
		}
		if neg.positive != p.positive {
			p.negative = neg.positive
		}
	}
	return p, nil
}
