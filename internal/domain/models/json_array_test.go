package models

import (
	"testing"

	"SuperStub/internal/wireregex"
)

// A regex can match any subset of these three values. Compare all 512
// possible overlap graphs with all six possible one-to-one assignments.
func TestUnorderedJSONOverlappingPatterns(t *testing.T) {
	items := []any{"a", "b", "c"}
	rules := make([]any, 8)
	for mask := range rules {
		chars := "x"
		for i, item := range items {
			if mask&(1<<i) != 0 {
				chars += item.(string)
			}
		}
		rule, err := wireregex.CompileFull("^[" + chars + "]$")
		if err != nil {
			t.Fatal(err)
		}
		rules[mask] = rule
	}
	pattern := jsonBodyPattern{ignoreOrder: true}
	for graph := 0; graph < 512; graph++ {
		expected := []any{rules[graph&7], rules[(graph>>3)&7], rules[graph>>6]}
		possible := false
		for _, permutation := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
			edges := (1 << permutation[0]) | (1 << (3 + permutation[1])) | (1 << (6 + permutation[2]))
			possible = possible || graph&edges == edges
		}
		if got := pattern.matchesValue(expected, items); got != possible {
			t.Fatalf("overlap graph %09b: got %v, want %v", graph, got, possible)
		}
	}
}
