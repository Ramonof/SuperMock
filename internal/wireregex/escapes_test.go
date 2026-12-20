package wireregex

import (
	"strings"
	"testing"
)

func TestJavaEscapedCodepoints(t *testing.T) {
	for _, tc := range []struct{ expr, want string }{
		{`\u0061\u00DF\u6771`, "aß東"},
		{`\uD83D\uDE00+`, "😀😀"},
		{`[\uD83D\uDE00-\uD83D\uDE09]`, "😃"},
		{`[\u0061-\u007A&&[^\u0062]]`, "c"},
		{`[\u005B\u005D\u005C\u002D\u005E\u0026]+`, `[]\-^&`},
		{`\u0028\u0029\u002B\u002E\u007C`, "()+.|"},
		{`\u005c\u0073`, `\s`},
		{`\\u0041\u0041`, `\u0041A`},
		{`\Q\u0041\e\cA\E\u0042`, `\u0041\e\cAB`},
		{`\e\c[\cA\ca\c?`, "\x1b\x1b\x01!\x7f"},
		{`\u0000\c@`, "\x00\x00"},
		{`\x41\x{1F600}`, "A😀"},
	} {
		re, err := Compile(`\A(?:` + tc.expr + `)\z`)
		if err != nil || !re.MatchString(tc.want) {
			t.Errorf("%q on %q: %v", tc.expr, tc.want, err)
		}
	}
	re, err := Compile(`[a-z&&[^\u0062]]+`)
	if err != nil || re.MatchString("b") {
		t.Fatal(err)
	}
	for _, bad := range []string{`\u`, `\u00x0`, `\uu0001`, `\u+123`, `\u-123`, `\uD800`, `\udc00`, `\ud800\u0030`, `\uDBFF\uD801`, `\c`, strings.Repeat(`\e`, 270000)} {
		if _, err := Compile(bad); err == nil {
			t.Errorf("accepted %.20q", bad)
		}
	}
}
