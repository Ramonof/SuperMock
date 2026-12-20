package wireregex

import (
	"regexp/syntax"
	"unicode/utf8"
)

// The two extra predicates coexist with ordinary word, line and text
// boundaries. A single pattern can switch between Java's two word modes.
const (
	unicodeBoundary syntax.EmptyOp = 1 << 6
	unicodeInterior syntax.EmptyOp = 1 << 7
)

func boundaryProgram(expr string, groups int) (*syntax.Prog, error) {
	tree, err := syntax.Parse(expr, syntax.Perl)
	if err != nil {
		return nil, err
	}
	found := false
	// syntax.Compile drops flags on assertions. Preserve U through
	// simplification and counted repetitions with two private capture
	// numbers, then turn the zero-length markers into predicates.
	var mark func(*syntax.Regexp)
	mark = func(re *syntax.Regexp) {
		if re.Op == syntax.OpWordBoundary || re.Op == syntax.OpNoWordBoundary {
			found = true
			if re.Flags&syntax.NonGreedy != 0 {
				id := groups + 1
				if re.Op == syntax.OpNoWordBoundary {
					id++
				}
				*re = syntax.Regexp{Op: syntax.OpCapture, Cap: id, Sub: []*syntax.Regexp{{Op: syntax.OpEmptyMatch}}}
			}
			return
		}
		for _, sub := range re.Sub {
			mark(sub)
		}
	}
	mark(tree)
	if !found {
		return nil, nil
	}
	prog, err := syntax.Compile(tree.Simplify())
	if err != nil {
		return nil, err
	}
	for i := range prog.Inst {
		inst := &prog.Inst[i]
		if inst.Op == syntax.InstCapture && int(inst.Arg)/2 > groups {
			if inst.Arg%2 == 1 {
				inst.Op = syntax.InstNop
			} else {
				inst.Op = syntax.InstEmptyWidth
				if int(inst.Arg)/2 == groups+1 {
					inst.Arg = uint32(unicodeBoundary)
				} else {
					inst.Arg = uint32(unicodeInterior)
				}
			}
		}
	}
	return prog, nil
}

func wordClass(name string) *syntax.Inst {
	ranges, err := parseRanges(properties[name], false)
	if err != nil || len(ranges) == 0 {
		panic("invalid JDK word class: " + name)
	}
	return &syntax.Inst{Op: syntax.InstRune, Rune: ranges}
}

var (
	letterDigit = wordClass("javaLetterOrDigit")
	nonSpacing  = wordClass("Mn")
	unicodeWord = wordClass("U=Word")
)

// Keep the base of an entire run of combining marks. Re-scanning to its
// start at every position would make long runs quadratic. Offsets returned
// to template callers are byte offsets into the original UTF-8 input.
type cursor struct {
	pos                 int
	prev                rune
	word, unicode, base bool
}

func (c cursor) step(input string) (cursor, syntax.EmptyOp) {
	r, n := utf8.DecodeRuneInString(input[c.pos:])
	if n == 0 {
		r = -1
	}
	next := cursor{prev: r, pos: c.pos + n}
	if r < utf8.RuneSelf {
		next.word = syntax.IsWordChar(r)
		next.unicode = next.word
		next.base = next.word && r != '_'
	} else {
		letter := letterDigit.MatchRune(r)
		mark := nonSpacing.MatchRune(r)
		next.word = letter || mark && c.base
		next.unicode = unicodeWord.MatchRune(r)
		// JDK 17's hasBaseCharacter walks backward by UTF-16 code unit.
		// A low surrogate immediately before a mark stops that walk.
		next.base = r <= 0xffff && next.word
	}
	ctx := syntax.EmptyOpContext(c.prev, r) &^ (syntax.EmptyWordBoundary | syntax.EmptyNoWordBoundary)
	if c.word != next.word {
		ctx |= syntax.EmptyWordBoundary
	} else {
		ctx |= syntax.EmptyNoWordBoundary
	}
	if c.unicode != next.unicode {
		ctx |= unicodeBoundary
	} else {
		ctx |= unicodeInterior
	}
	return next, ctx
}
