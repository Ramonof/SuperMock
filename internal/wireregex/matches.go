package wireregex

import (
	"errors"
	"regexp/syntax"
	"unicode/utf8"
)

// Matcher.find() includes an empty match immediately after a non-empty one.
// Go's FindAll omits it. Restore that match with its original boundary context
// and capture groups, without repeatedly searching the remaining input.
func (p *Pattern) FindAll(input string, limit int) ([][]int, error) {
	tooMany := errors.New("too many regular expression matches")
	if p.prog != nil {
		s := p.scanner(input, p.NumSubexp())
		var result [][]int
		for {
			m := s.find(false)
			if m == nil {
				return result, nil
			}
			if len(result) >= limit {
				return nil, tooMany
			}
			result = append(result, m)
			if m[0] == m[1] {
				if s.at.pos == len(input) {
					return result, nil
				}
				s.at, _ = s.at.step(input)
			}
		}
	}
	pattern := p.native
	matches := pattern.FindAllStringSubmatchIndex(input, limit+1)
	if len(matches) > limit {
		return nil, tooMany
	}
	if prefix, _ := pattern.LiteralPrefix(); prefix != "" || len(matches) == 0 {
		return matches, nil
	}
	var program *syntax.Prog
	cached := map[syntax.EmptyOp][]int{}
	var result [][]int
	copied := 0
	for i, m := range matches {
		end := m[1]
		if end == m[0] || i+1 < len(matches) && matches[i+1][0] == end {
			continue
		}
		before, after := rune(-1), rune(-1)
		if end > 0 {
			before, _ = utf8.DecodeLastRuneInString(input[:end])
		}
		if end < len(input) {
			after, _ = utf8.DecodeRuneInString(input[end:])
		}
		context := syntax.EmptyOpContext(before, after)
		groups, ok := cached[context]
		if !ok {
			if program == nil {
				expr, err := syntax.Parse(pattern.String(), syntax.Perl)
				if err != nil {
					return nil, err
				}
				program, err = syntax.Compile(expr.Simplify())
				if err != nil {
					return nil, err
				}
			}
			groups = emptyRegexGroups(program, context, pattern.NumSubexp())
			cached[context] = groups
		}
		if groups == nil {
			continue
		}
		if len(result)+len(matches)-copied >= limit {
			return nil, tooMany
		}
		extra := make([]int, len(groups))
		for j, pos := range groups {
			if pos >= 0 {
				extra[j] = end
			} else {
				extra[j] = -1
			}
		}
		result = append(result, matches[copied:i+1]...)
		result = append(result, extra)
		copied = i + 1
	}
	if result == nil {
		return matches, nil
	}
	return append(result, matches[copied:]...), nil
}

// Walk only transitions that consume no input. Following alternatives in engine
// order preserves which optional groups participated at this boundary.
func emptyRegexGroups(program *syntax.Prog, context syntax.EmptyOp, count int) []int {
	visited := make([]bool, len(program.Inst))
	groups := make([]int, 2*(count+1))
	for i := 2; i < len(groups); i++ {
		groups[i] = -1
	}
	var match func(uint32) bool
	match = func(pc uint32) bool {
		if visited[pc] {
			return false
		}
		visited[pc] = true
		inst := program.Inst[pc]
		switch inst.Op {
		case syntax.InstMatch:
			return true
		case syntax.InstNop:
			return match(inst.Out)
		case syntax.InstAlt, syntax.InstAltMatch:
			return match(inst.Out) || match(inst.Arg)
		case syntax.InstEmptyWidth:
			return context&syntax.EmptyOp(inst.Arg) == syntax.EmptyOp(inst.Arg) && match(inst.Out)
		case syntax.InstCapture:
			if match(inst.Out) {
				groups[inst.Arg] = 0
				return true
			}
		}
		return false
	}
	if match(uint32(program.Start)) {
		return groups
	}
	return nil
}
