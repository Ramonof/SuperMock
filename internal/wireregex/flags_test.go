package wireregex

import "testing"

func TestUnicodeFlagScope(t *testing.T) {
	for _, tc := range []struct{ expr, yes, no string }{
		{`(?U)\d+`, "३９", "十"},
		{`(?U)\W+`, "#😀", "猫"},
		{`(?U)\s+`, "\u0085\u00a0\u3000", "\u180e"},
		{`(?U)\p{Alnum}+\p{Blank}`, "Ж９\u2002", "Ж９\n"},
		{`(?U)\p{Print}`, "茶", "\t"},
		{`(?U)\p{Graph}`, "。", "\u00a0"},
		{`(?U)\p{Lower}\p{Upper}`, "éÉ", "Éé"},
		{`(?U:\d+)\d`, "１２3", "１２３"},
		{`(?U)(?-U:\w+(?U:\d+))\d`, "X５３", "Ж５３"},
		{`((?U)\w+)-\w+`, "Ж-a", "Ж-б"},
		{`(?iU:a\d)(?-U:\D)`, "A８９", "a89"},
		{`(?U)(?-U)\d`, "1", "２"},
		{`(?U)[\w&&[^\d]]+`, "あ\u200Cé", "a٢"},
		{`[(?U)]\d`, "U5", "U５"},
		{`\Q(?U)\E\d`, "(?U)1", "(?U)５"},
		{`(?U)[()]\d`, "(５", "(a"},
		{`(?U)([()])(?-U:\w+)\w`, ")AЖ", ")ЯЖ"},
		{`\p{IsWord}\p{IsAlpha}\p{IsAlnum}`, "_Я３", "_Я!"},
		{`(?U)\d+\p{ASCII}`, "१a", "१é"},
	} {
		re, err := Compile(`\A(?:` + tc.expr + `)\z`)
		if err != nil {
			t.Fatalf("%s: %.120s", tc.expr, err)
		}
		if !re.MatchString(tc.yes) || re.MatchString(tc.no) {
			t.Errorf("%s matched yes=%t no=%t", tc.expr, re.MatchString(tc.yes), re.MatchString(tc.no))
		}
	}
}

func TestUnicodeModeKeepsQuantifiersGreedy(t *testing.T) {
	for _, pattern := range []string{`(?U)(a+)(b*)`, `(?U:(a+))(b*)`, `(?U)(\w+)(\d*)`} {
		re, err := Compile(pattern)
		if err != nil {
			t.Fatal(err)
		}
		got, err := re.FindAll("aaa", 1)
		if err != nil || len(got) != 1 || len(got[0]) != 6 || got[0][2] != 0 || got[0][3] != 3 {
			t.Error(pattern, got)
		}
	}
}
