package wireregex

import (
	"strings"
	"testing"
)

func TestJavaClassAlgebra(t *testing.T) {
	for _, tc := range []struct{ pattern, yes, no string }{
		{`[a-d[m-p]]`, "abcmp", "e]"},
		{`[a-z&&[^aeiou]]`, "bcdf", "aeo&]"},
		{`[a-z&&b-f&&d-z]`, "def", "abcg"},
		{`[^a-c&&[c-f]]`, "abdef&", "c"},
		{`[a&&[^a]]`, "", "a]"},
		{`[[a&&b]c]`, "c", "ab"},
		{`[[a-z]&&[^aeiou]&&[^x-z]]`, "brs", "axy"},
		{`[a&&]`, "a", "&b"},
		{`[&&a]`, "a", "&b"},
		{`[a&b]`, "a&b", "c"},
		{`[a-z&&^b]`, "b", "ac^"},
		{`[[a]-c]`, "ac-", "b"},
		{`[a-[c]]`, "ac-", "b"},
		{`[\p{L}&&[^\p{Lu}]]`, "bdλ茶", "QЯ"},
		{`[\h&&[^\t ]]`, "\u3000\u2007", "\t a"},
		{`[\H&&[\v]]`, "\n\u2028", " \u00a0"},
		{`[[:digit:]&&[^5]]`, "012", "5a"},
		{`[\Q&[]\E]`, "&[]", "q"},
		{`[\[\]\&]`, "[]&", "x"},
		{`(?i)[a-z&&[^b]]`, "aAxX", "bB"},
		{`(?i:[a-z&&[^B]])`, "pP", "Bb"},
		{`[a-z&&[A-Z]]`, "", "aZ"},
	} {
		re, err := Compile(`\A(?:` + tc.pattern + `)\z`)
		if err != nil {
			t.Fatal(tc.pattern, err)
		}
		for _, r := range tc.yes + tc.no {
			if re.MatchString(string(r)) != strings.ContainsRune(tc.yes, r) {
				t.Errorf("%s on %q", tc.pattern, r)
			}
		}
	}
}

func TestJavaClassesScopesAndLimits(t *testing.T) {
	for _, tc := range []struct{ pattern, value string }{
		{`(?i:([a-z&&[^b]]+))([A-Z&&[^D]])`, "aXQ"},
		{`(?i)(?-i:[a-z&&[a]])[b&&B]`, "aB"},
		{`\Q[a-z&&[^b]]\E[0-9&&[^4]]`, "[a-z&&[^b]]7"},
		{`[[]abc[]]`, "[abc]"},
		{`\[[a-z&&[^b]]\]`, "[x]"},
	} {
		re, err := Compile(tc.pattern)
		if err != nil {
			t.Fatal(err)
		}
		if span := re.FindStringIndex(tc.value); span == nil || span[0] != 0 || span[1] != len(tc.value) {
			t.Error(tc, err)
		}
	}
	for _, bad := range []string{`[a&&[b]`, `[b&&[`, `[&&]`, `[a&&[\R]]`, `[d-a&&[b]]`, `[\Qabc]`, strings.Repeat("[a", 66) + strings.Repeat("]", 66)} {
		if _, err := Compile(bad); err == nil {
			t.Error("accepted", bad)
		}
	}
}
