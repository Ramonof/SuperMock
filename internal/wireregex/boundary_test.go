package wireregex

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestJavaBoundarySearch(t *testing.T) {
	for _, tc := range []struct {
		expr, input string
		want        [][]int
	}{
		{`\b`, "  чай!", [][]int{{2, 2}, {8, 8}}},
		{`\B`, "", [][]int{{0, 0}}},
		{`(?U:\b){2}(‿)(?-U:\B)`, "‿", [][]int{{0, 3, 0, 3}}},
		{`\b(а|аб)`, "аб", [][]int{{0, 2, 0, 2}}},
		{`\b(а|аб)\b`, "аб", [][]int{{0, 4, 0, 4}}},
		{`(?U:\b)(.)(\B)(.)\b`, "‿?ж", [][]int{{0, 4, 0, 3, 3, 3, 3, 4}}},
		{`(?U:\b)(.)(\B)(.)\b`, "‿? ", nil},
		{`(?U:\b)(.)(\B)(.)\b`, "‿!ж!", [][]int{{0, 4, 0, 3, 3, 3, 3, 4}}},
		{`\b|(?U:\b)`, "‿", [][]int{{0, 0}, {3, 3}}},
		{`\b`, "e\u0301\u0301 _\u0301", [][]int{{0, 0}, {5, 5}, {6, 6}, {7, 7}}},
		{`(?U)\b`, "e\u0301\u0301 _\u0301", [][]int{{0, 0}, {5, 5}, {6, 6}, {9, 9}}},
		{`(?m)^\b(.+?)\b$`, "чай\nчай", [][]int{{0, 6, 0, 6}, {7, 13, 7, 13}}},
		{`(\b)?(猫)|(ц)\b`, "猫 ц", [][]int{{0, 3, 0, 0, 0, 3, -1, -1}, {4, 6, -1, -1, -1, -1, 4, 6}}},
	} {
		p, err := Compile(tc.expr)
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.FindAll(tc.input, len(tc.want))
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s on %q: got %v, %v; want %v", tc.expr, tc.input, got, err, tc.want)
		}
		if len(tc.want) > 0 {
			if _, err = p.FindAll(tc.input, len(tc.want)-1); err == nil {
				t.Error("limit ignored", tc.expr)
			}
		}
	}
}

func TestJavaBoundaryFull(t *testing.T) {
	for _, expr := range []string{`\bк|кот\b`, `\bк.*?`, `(?U)\b(?:к|кот)\b`} {
		p, err := CompileFull(expr)
		if err != nil || !p.MatchString("кот") || p.MatchString("!кот") {
			t.Error(expr, err)
		}
	}
	for _, expr := range []string{`\\b`, `\Q\b\E`, `(?U)\Q\b\E`} {
		p, err := Compile(expr)
		if err != nil || p.prog != nil || !p.MatchString(`\b`) {
			t.Error(expr, err)
		}
	}
}

// Both engines agree on ASCII. Compare branch priority, captures, empty
// matches, greedy/reluctant repetition and multiline anchors exhaustively.
func TestJavaBoundaryASCII(t *testing.T) {
	for _, expr := range []string{`\b(a|aa)`, `(a*?)\B(.)?`, `\b|a+`, `(?:\b|(a))*?b`, `(?m)^(\b.*)$`, `\b((ab)?(a+))\b`, `\B(\w+?)(a)?`, `(?s)(\b.+?)(\b|$)`, `\b(\b)?`, `(\ba?)*`, `\b(a+|b)|\B(.+)`} {
		p, err := Compile(expr)
		if err != nil {
			t.Fatal(err)
		}
		ref := &Pattern{native: regexp.MustCompile(expr)}
		for i := 0; i < 1365; i++ {
			var b strings.Builder
			for j := i; j > 0; j = (j - 1) / 4 {
				b.WriteByte("ab \n"[(j-1)%4])
			}
			input := b.String()
			got, gerr := p.FindAll(input, 16)
			want, werr := ref.FindAll(input, 16)
			if gerr != nil || werr != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("%s on %q got %v, want %v", expr, input, got, want)
			}
		}
	}
}
