package samplepattern

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCompileBoundedPatterns(t *testing.T) {
	for _, tc := range []struct {
		pattern string
		n       uint64
	}{
		{`^SKU-[0-9]+$`, 20}, {`^([A-F]{2})[0-9]{1,100}-Z$`, 37},
		{`^Я[а-я]*$`, 15}, {`^ab?c$`, 2}, {`^ab?c$`, 3}, {`^(foo|bar)-\d{3}$`, 7},
	} {
		makeValue, err := Compile(tc.pattern, tc.n, &tc.n)
		if err != nil {
			t.Fatal(tc, err)
		}
		re := regexp.MustCompile(tc.pattern)
		for range 40 {
			got := makeValue()
			if !re.MatchString(got) || !utf8.ValidString(got) || uint64(utf8.RuneCountInString(got)) != tc.n {
				t.Fatalf("%s: %q", tc.pattern, got)
			}
		}
	}
}

func TestCompileRejectsImpossibleOrExcessivePatterns(t *testing.T) {
	for _, p := range []string{`^[0-9]{3}$`, `a^b`, `[`, strings.Repeat("a", 2049), `((((ab*)*)*)*)*`} {
		if _, err := Compile(p, 5, nil); err == nil {
			t.Fatalf("accepted %q", p)
		}
	}
}
