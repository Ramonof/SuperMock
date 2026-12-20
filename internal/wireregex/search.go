package wireregex

import (
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
)

// Pattern uses the standard engine unless a word assertion requires
// inspecting Unicode characters on both sides of a position.
type Pattern struct {
	native *regexp.Regexp
	prog   *syntax.Prog
}

func Compile(expr string) (*Pattern, error) {
	re, err := compileNative(expr)
	if err != nil {
		return nil, err
	}
	p := &Pattern{native: re}
	if strings.Contains(expr, `\b`) || strings.Contains(expr, `\B`) {
		p.prog, err = boundaryProgram(re.String(), re.NumSubexp())
		if err != nil {
			return nil, err
		}
	}
	return p, nil
}

func (p *Pattern) NumSubexp() int        { return p.native.NumSubexp() }
func (p *Pattern) SubexpNames() []string { return p.native.SubexpNames() }

func (p *Pattern) FindStringIndex(s string) []int {
	if p.prog == nil {
		return p.native.FindStringIndex(s)
	}
	return p.scanner(s, 0).find(false)
}

func (p *Pattern) MatchString(s string) bool {
	if p.prog == nil {
		return p.native.MatchString(s)
	}
	return p.FindStringIndex(s) != nil
}

type FullPattern Pattern

// CompileFull is for request conditions. A shorter alternative must not
// hide a full-value match at the same offset.
func CompileFull(expr string) (*FullPattern, error) {
	p, err := Compile(expr)
	if err != nil {
		return nil, err
	}
	p.native.Longest()
	return (*FullPattern)(p), nil
}

func (p *FullPattern) MatchString(s string) bool {
	if p.prog != nil {
		return (*Pattern)(p).scanner(s, 0).find(true) != nil
	}
	span := p.native.FindStringIndex(s)
	return span != nil && span[0] == 0 && span[1] == len(s)
}

type thread struct {
	pc     uint32
	start  int
	groups []int
}

type scanner struct {
	input          string
	prog           *syntax.Prog
	at             cursor
	seen           []int
	generation     int
	empty          []int
	pending, stack []thread
}

func (p *Pattern) scanner(input string, groups int) *scanner {
	s := &scanner{input: input, prog: p.prog, seen: make([]int, len(p.prog.Inst)), at: cursor{prev: -1}, empty: make([]int, 2*groups)}
	for i := range s.empty {
		s.empty[i] = -1
	}
	return s
}

// Ordered Thompson simulation. At each offset the first thread to visit
// an instruction has priority over every later one. Captures never affect
// control flow, so even nested repetitions need no backtracking.
func (s *scanner) find(full bool) []int {
	var best []int
	var end cursor
	s.pending = s.pending[:0]
	for at := s.at; ; {
		next, context := at.step(s.input)
		s.generation++
		s.stack = s.stack[:0]
		if best == nil && (!full || at.pos == 0) {
			s.stack = append(s.stack, thread{uint32(s.prog.Start), at.pos, s.empty})
		}
		// Put higher-priority paths on top, ahead of later search starts.
		for i := len(s.pending) - 1; i >= 0; i-- {
			s.stack = append(s.stack, s.pending[i])
		}
		s.pending = s.pending[:0]
	threads:
		for len(s.stack) > 0 {
			last := len(s.stack) - 1
			t := s.stack[last]
			s.stack = s.stack[:last]
			owned := false
			for s.seen[t.pc] != s.generation {
				s.seen[t.pc] = s.generation
				inst := &s.prog.Inst[t.pc]
				t.pc = inst.Out
				switch inst.Op {
				case syntax.InstAlt, syntax.InstAltMatch:
					other := t
					other.pc = inst.Arg
					s.stack = append(s.stack, other)
					owned = false
					continue
				case syntax.InstNop:
					continue
				case syntax.InstCapture:
					if len(t.groups) > 0 {
						if !owned {
							t.groups = slices.Clone(t.groups)
							owned = true
						}
						t.groups[inst.Arg-2] = at.pos
					}
					continue
				case syntax.InstEmptyWidth:
					if context&syntax.EmptyOp(inst.Arg) != 0 {
						continue
					}
				case syntax.InstMatch:
					if !full || at.pos == len(s.input) {
						best = append(best[:0], t.start, at.pos)
						best = append(best, t.groups...)
						end = at
						// Only higher-priority consuming paths already
						// queued for the next position can improve this.
						break threads
					}
				case syntax.InstRune, syntax.InstRune1, syntax.InstRuneAny, syntax.InstRuneAnyNotNL:
					if next.prev >= 0 && inst.MatchRune(next.prev) {
						s.pending = append(s.pending, t)
					}
				}
				break
			}
		}
		if next.prev < 0 || len(s.pending) == 0 && (best != nil || full) {
			if best != nil {
				s.at = end
			}
			return best
		}
		at = next
	}
}
