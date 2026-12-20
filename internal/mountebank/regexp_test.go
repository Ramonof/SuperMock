package mountebank

import (
	"regexp"
	"strings"
	"testing"
	"unicode"
)

func TestMountebankWhitespaceClasses(t *testing.T) {
	for _, pattern := range []string{`^\s$`, `^[\s]$`, `^[^\S]$`, `^\S$`, `^[\S]$`, `^[^\s]$`} {
		expr, err := predicatePattern(pattern, true)
		if err != nil {
			t.Fatal(err)
		}
		re := regexp.MustCompile(expr)
		for _, r := range []rune{
			0, 8, 9, 10, 11, 12, 13, 14, 31, 32, 33, 0x85, 0x9f, 0xa0, 0xa1, 0x167f, 0x1680, 0x1681,
			0x1fff, 0x2000, 0x200a, 0x200b, 0x2027, 0x2028, 0x2029, 0x202a, 0x202e, 0x202f, 0x2030,
			0x205e, 0x205f, 0x2060, 0x2fff, 0x3000, 0x3001, 0xfefe, 0xfeff, 0xff00, 0x10ffff,
		} {
			want := unicode.Is(unicode.Zs, r) || r >= 9 && r <= 13 || r == 0x2028 || r == 0x2029 || r == 0xfeff
			if strings.Contains(pattern, `\S`) != strings.Contains(pattern, "[^") {
				want = !want
			}
			if re.MatchString(string(r)) != want {
				t.Errorf("%s: U+%04X want %t", pattern, r, want)
			}
		}
	}
}

func TestMountebankEscapes(t *testing.T) {
	for pattern, value := range map[string]string{
		`^\u002E\u005B\u005C\u005D$`: ".[\\]",
		`^[\u0410-\u042F]+$`:         "БАР",
		`^\uD83D\uDE00$`:             "😀", `^\\u002e$`: `\u002e`,
		`^[\b]\cJ\ca$`: "\b\n\x01", `^\bword\b$`: "word",
	} {
		expr, err := predicatePattern(pattern, true)
		if err != nil || !regexp.MustCompile(expr).MatchString(value) {
			t.Error(pattern, value, err)
		}
	}
	for _, pattern := range []string{`\u12`, `\uD800`, `\uDE00`, `\uDc00\uD800`, `\u12xy`, `\c`, `\c2`, strings.Repeat(`\S`, 10000)} {
		if _, err := predicatePattern(pattern, true); err == nil {
			t.Errorf("accepted %.30s", pattern)
		}
	}
}
