package wireregex

import (
	"regexp"
	"strings"
	"testing"
)

func TestJavaPropertyTable(t *testing.T) {
	seen := map[string]bool{}
	for line := range strings.Lines(propertyTable) {
		keys, body, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok || keys == "" || body == "" {
			t.Fatalf("invalid table row %.80q", line)
		}
		if _, err := regexp.Compile("[" + body + "]"); err != nil {
			t.Fatal(keys, err)
		}
		for key := range strings.FieldsSeq(keys) {
			if seen[key] || properties[key] != body {
				t.Error("invalid property alias", key)
			}
			seen[key] = true
		}
	}
	if len(seen) < 650 {
		t.Fatal("incomplete JDK 17 properties", len(seen))
	}
}

func TestJavaProperties(t *testing.T) {
	for _, tc := range []struct{ pattern, yes, no string }{
		{`\p{sc=Cyrl}`, "Жя", "ΩD"},
		{`\p{script=Hiragana}`, "かな", "カA"},
		{`\p{IsLatin}`, "ßÅ", "Ж猫"},
		{`\p{InGreek}`, ";Ω", "Aἀ"},
		{`\p{IsGreek}`, "ἀΩ", ";A"},
		{`\p{block=Greek_and_Coptic}`, ";Ω", "Aἀ"},
		{`\p{blk=Basic_Latin}`, "0A!", "éβ"},
		{`\p{IsAlphabetic}`, "A猫ⅰ", "9."},
		{`\p{javaLetter}`, "A猫", "9ⅰ"},
		{`\p{IsDigit}`, "٢３", "αⅳ"},
		{`\p{Digit}`, "29", "٢３"},
		{`\p{javaWhitespace}`, "\t\u001c", "\u00A0\u0085"},
		{`\p{IsWhite_Space}`, "\u00A0\u0085", "\u001c"},
		{`\p{javaMirrored}`, "<>(", "Az"},
		{`\p{IsAssigned}`, "茶😀", "\u0378"},
		{`\p{IsJoin_Control}`, "\u200C\u200D", "."},
		{`\P{IsLetter}`, "0-", "Aя"},
		{`\p{general_category=Lu}`, "ÉΣ", "aé"},
		{`\pL`, "ĀЯ", "2-"},
		{`[\p{L}&&\P{IsLatin}]`, "βЯ", "A7"},
		{`[\p{Alpha}\p{Digit}_]`, "A_9", "фβ"},
		{`[^\p{IsLatin}]`, "βλ", "XY"},
	} {
		re, err := Compile(`\A(?:` + tc.pattern + `)\z`)
		if err != nil {
			t.Fatalf("%s: %.135s", tc.pattern, err)
		}
		for _, r := range tc.yes + tc.no {
			if re.MatchString(string(r)) != strings.ContainsRune(tc.yes, r) {
				t.Errorf("%s on %q", tc.pattern, r)
			}
		}
	}
}

func TestJavaPropertySyntax(t *testing.T) {
	for _, raw := range []string{`\p{NotAProperty}`, `\p{In}`, `\p{sc=}`, `\p{}`, `\p{IsLatin`, `\p{blk=bad}`, strings.Repeat(`\p{L}`, 200)} {
		if _, err := Compile(raw); err == nil {
			t.Errorf("accepted %.32s", raw)
		}
	}
	for _, raw := range []string{`\Q\p{L}\E`, `\\p\{L\}`} {
		re, err := Compile(raw)
		if err != nil || !re.MatchString(`\p{L}`) {
			t.Error(raw, err)
		}
	}
}
