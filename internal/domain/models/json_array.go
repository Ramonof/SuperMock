package models

import (
	"encoding/binary"
	"slices"

	"SuperStub/internal/wireregex"
)

// Assign the same ID to equal literal subtrees. Compound keys consist of a
// type tag and self-delimiting child IDs, so nested arrays need no escaping.
type jsonValueIndex map[any]int
type compoundKey string

func (idx jsonValueIndex) intern(key any) int {
	if id, found := idx[key]; found {
		return id
	}
	id := len(idx) + 1
	idx[key] = id
	return id
}

func (idx jsonValueIndex) literalID(v any, allowExtra bool) (int, bool) {
	switch item := v.(type) {
	case jsonPlaceholder, *wireregex.FullPattern:
		return 0, false
	case []any:
		if allowExtra {
			return 0, false
		}
		ids := make([]int, 0, len(item))
		for _, child := range item {
			id, literal := idx.literalID(child, false)
			if !literal {
				return 0, false
			}
			ids = append(ids, id)
		}
		slices.Sort(ids)
		key := []byte{'['}
		for _, id := range ids {
			key = binary.AppendUvarint(key, uint64(id))
		}
		return idx.intern(compoundKey(key)), true
	case map[string]any:
		if allowExtra {
			return 0, false
		}
		names := make([]string, 0, len(item))
		for name := range item {
			names = append(names, name)
		}
		slices.Sort(names)
		key := []byte{'{'}
		for _, name := range names {
			id, literal := idx.literalID(item[name], false)
			if !literal {
				return 0, false
			}
			key = binary.AppendUvarint(key, uint64(idx.intern(name)))
			key = binary.AppendUvarint(key, uint64(id))
		}
		return idx.intern(compoundKey(key)), true
	default:
		return idx.intern(item), true
	}
}

func (p *jsonBodyPattern) matchesUnordered(expected, actual []any) bool {
	if len(expected) == 0 {
		return true // The caller already checked both lengths.
	}
	index := jsonValueIndex{}
	counts := map[int]int{}
	var patterns []any
	for _, item := range expected {
		if id, literal := index.literalID(item, p.ignoreExtra); literal {
			counts[id]++
		} else {
			patterns = append(patterns, item)
		}
	}
	if len(counts) == 0 {
		return p.assignPatterns(patterns, actual)
	}
	var remaining []any
	required := len(expected) - len(patterns)
	for _, item := range actual {
		if id, ok := index.literalID(item, p.ignoreExtra); ok && counts[id] > 0 {
			counts[id]--
			required--
		} else if len(patterns) > 0 {
			remaining = append(remaining, item)
		}
	}
	return required == 0 && (len(patterns) == 0 || p.assignPatterns(patterns, remaining))
}

// Match each pattern to a distinct element. When all its candidates are
// claimed, find an alternating path that moves earlier patterns to other
// candidates. Keep only assignments and predecessors, not a dense edge matrix.
func (p *jsonBodyPattern) assignPatterns(patterns, items []any) bool {
	free := make([]int, len(items))
	for i := range free {
		free[i] = i
	}
	assigned := make([]int, len(patterns))
	owner := make([]int, len(items))
	seen := make([]int, len(items))
	parent := make([]int, len(items))
	queue := make([]int, 0, len(patterns))
	for root := range patterns {
		queue = append(queue[:0], root)
		found := false
		for head := 0; head < len(queue) && !found; head++ {
			e := queue[head]
			for k, j := range free {
				if !p.matchesValue(patterns[e], items[j]) {
					continue
				}
				free[k] = free[len(free)-1]
				free = free[:len(free)-1]
				for {
					old := assigned[e]
					assigned[e], owner[j] = j, e+1
					if e == root {
						break
					}
					e, j = parent[old], old
				}
				found = true
				break
			}
			if !found {
				for j, holder := range owner {
					if holder != 0 && seen[j] != root+1 && p.matchesValue(patterns[e], items[j]) {
						seen[j], parent[j] = root+1, e
						queue = append(queue, holder-1)
					}
				}
			}
		}
		if !found {
			return false
		}
	}
	return true
}
