package responsefile

import "testing"

func TestSelection(t *testing.T) {
	const pattern = "pages/{{request.query.lang}}/doc+[{{{request.query.id}}}].txt"
	const path = "pages/fr/doc+[1].txt"
	if err := ValidateSelection(pattern, []string{path, "pages/de/doc+[2].txt"}); err != nil {
		t.Fatal(err)
	}
	for _, names := range [][]string{
		nil, {path, path}, {""}, {"pages/../doc+[1].txt"}, {"pages/.hidden/doc+[1].txt"},
		{"pages/fr/sub/doc+[1].txt"}, {"pages/fr/doc1.txt"}, {"pages/fr/doc+[1].txt.bak"},
		{"pages/c:/doc+[1].txt"}, {"pages/a\\b/doc+[1].txt"}, {"pages/{{unknown}}/doc+[1].txt"},
	} {
		if ValidateSelection(pattern, names) == nil {
			t.Errorf("accepted %q", names)
		}
	}
	for _, name := range []string{"", ".", "/response", "foo/../{{key}}", "{{broken", "a\x00b", "c:/tmp/file"} {
		if _, err := Parse(name); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}
