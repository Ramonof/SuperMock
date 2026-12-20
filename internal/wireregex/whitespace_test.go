package wireregex

import (
	"strings"
	"testing"
)

func TestJavaWhitespaceClasses(t *testing.T) {
	// Reference results from java.util.regex.Pattern (JDK 17), in input order.
	values := []string{" ", "\t", "\u00a0", "\u180e", "\u200b", "\v", "\r", "\n", "\r\n", "\u0085", "\u2028", "\u2029", "a", `\h`}
	for expr, want := range map[string]string{
		`\h`: "11110000000000", `\H`: "00001111011110",
		`\v`: "00000111011100", `\V`: "11111000000010",
		`\s`: "11000111000000", `\S`: "00111000011110",
		`\R`: "00000111111100", `\R\R`: "00000000100000",
		`[\h-Z]`: "11110000000000", `[\v-\r]`: "00000110000000",
		`[a\H]`: "00001111011110", `[\S\h]`: "11111000011110",
		`\Q\h\E`: "00000000000001",
	} {
		re, err := Compile(`\A(?:` + expr + `)\z`)
		if err != nil {
			t.Fatal(expr, err)
		}
		for i, v := range values {
			if re.MatchString(v) != (want[i] == '1') {
				t.Errorf("%s on %q expected %c", expr, v, want[i])
			}
		}
	}
}

func TestJavaWhitespaceGrammar(t *testing.T) {
	for _, tc := range []struct{ pattern, input string }{
		{`\\h\h\\R`, "\\h\t\\R"},
		{`\Q\R\h\v\E\R+`, "\\R\\h\\v\n\u2028"},
		{`[[:digit:]\h]+`, "4\u20025"},
		{`[]\h]+`, "]\t"},
		{`[\]\v]+`, "]\n"},
		{`[^\H]+`, "\u200a\u205f\u3000"},
		{`\h{3}\R\V`, "\u1680\u202f\u3000\r\n🐱"},
		{`[\-\h]+`, "-\t"},
	} {
		re, err := Compile(`\A(?:` + tc.pattern + `)\z`)
		if err != nil || !re.MatchString(tc.input) {
			t.Error(tc, err)
		}
	}
	for _, pattern := range []string{`[a-\h]`, `[\R]`, `\h[`, `\h\`, `(?=a)\H`, strings.Repeat(`\H`, 20000)} {
		if _, err := Compile(pattern); err == nil {
			t.Errorf("accepted %.30s", pattern)
		}
	}
}
