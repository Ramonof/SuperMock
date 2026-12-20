// Package samplepattern generates bounded sample strings for API schemas.
package samplepattern

import (
	"errors"
	"regexp"
	"regexp/syntax"
	"unicode/utf8"

	"github.com/brianvoe/gofakeit/v7"
)

// Compile returns a generator of bounded full matches. It verifies each result
// against the original expression, even when a repetition was narrowed.
func Compile(pattern string, minimum uint64, maximum *uint64) (func() string, error) {
	if len(pattern) > 2048 {
		return nil, errors.New("pattern exceeds 2048 bytes")
	}
	tree, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return nil, err
	}
	if regexBudget(tree) > 65536 {
		return nil, errors.New("pattern expansion exceeds 65536 steps")
	}
	source := pattern
	if minimum > 0 || maximum != nil {
		if narrowRepeat(tree, minimum, maximum) {
			source = tree.String()
			if len(source) > 2048 || regexBudget(tree) > 65536 {
				return nil, errors.New("pattern expansion exceeds generation limit")
			}
		}
	}
	full, err := regexp.Compile("^(?:" + pattern + ")$")
	if err != nil {
		return nil, err
	}
	// Keep a known matching sample for patterns with zero-width assertions.
	valid := func(s string) bool {
		n := uint64(utf8.RuneCountInString(s))
		return n >= minimum && (maximum == nil || n <= *maximum) && utf8.ValidString(s) && len(s) <= 65536 && full.MatchString(s)
	}
	probe := gofakeit.New(1)
	for i := 0; i < 16; i++ {
		if saved := probe.Regex(source); valid(saved) {
			return func() string {
				if v := gofakeit.Regex(source); valid(v) {
					return v
				}
				return saved
			}, nil
		}
	}
	return nil, errors.New("cannot generate a matching sample for this pattern")
}

func regexBudget(node *syntax.Regexp) int {
	size := max(1, len(node.Rune))
	for _, sub := range node.Sub {
		size += regexBudget(sub)
		if size > 65536 {
			return 65537
		}
	}
	switch node.Op {
	case syntax.OpStar, syntax.OpPlus:
		size *= 10
	case syntax.OpRepeat:
		size *= max(1, node.Min, min(10, node.Max))
	}
	return min(size, 65537)
}

// A single variable-width field in a fixed-width code can have an exact
// schema length, e.g. ^SKU-[0-9]+$ with minLength=maxLength=20. Narrow it
// before sampling rather than relying on a random choice of repeat count.
func narrowRepeat(tree *syntax.Regexp, minimum uint64, maximum *uint64) bool {
	var field *syntax.Regexp
	var fixed int
	var scan func(*syntax.Regexp) bool
	scan = func(node *syntax.Regexp) bool {
		switch node.Op {
		case syntax.OpConcat, syntax.OpCapture:
			for _, child := range node.Sub {
				if !scan(child) {
					return false
				}
			}
		case syntax.OpLiteral:
			fixed += len(node.Rune)
		case syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL:
			fixed++
		case syntax.OpStar, syntax.OpPlus, syntax.OpRepeat, syntax.OpQuest:
			atom := node.Sub[0]
			switch atom.Op {
			case syntax.OpLiteral:
				if len(atom.Rune) != 1 {
					return false
				}
			case syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL:
			default:
				return false
			}
			if node.Op == syntax.OpRepeat && node.Min == node.Max {
				fixed += node.Min
				return true
			}
			if field != nil {
				return false
			}
			field = node
		case syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText, syntax.OpWordBoundary, syntax.OpNoWordBoundary, syntax.OpEmptyMatch:
		default:
			return false
		}
		return true
	}
	if !scan(tree) || field == nil || minimum > 65536 {
		return false
	}
	lo, hi := 0, 1000
	switch field.Op {
	case syntax.OpPlus:
		lo = 1
	case syntax.OpQuest:
		hi = 1
	case syntax.OpRepeat:
		lo = field.Min
		if field.Max >= 0 {
			hi = field.Max
		}
	}
	lo = max(lo, int(minimum)-fixed)
	if maximum != nil && *maximum <= 65536 {
		hi = min(hi, int(*maximum)-fixed)
	}
	if lo > hi {
		return false
	}
	field.Op, field.Min, field.Max = syntax.OpRepeat, lo, hi
	return true
}
