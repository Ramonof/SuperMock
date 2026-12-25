package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestWikiNavigationAndExamples(t *testing.T) {
	root := filepath.Join("..", "..", "docs", "wiki")
	pages, err := filepath.Glob(filepath.Join(root, "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	index := read(filepath.Join(root, "README.md"))
	links := regexp.MustCompile(`\]\(([^)]+)\)`)
	for _, page := range pages {
		name := filepath.Base(page)
		if name != "README.md" && !strings.Contains(index, "]("+name+")") {
			t.Errorf("%s missing from wiki index", name)
		}
		body := strings.ReplaceAll(read(page), "\r\n", "\n")
		for _, m := range links.FindAllStringSubmatch(body, -1) {
			target, _, _ := strings.Cut(m[1], "#")
			if target == "" || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "http://") {
				continue
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(target))); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
		blocks := strings.Split(body, "```")
		if len(blocks)%2 == 0 {
			t.Errorf("%s has an unclosed code block", name)
		}
		for i := 1; i < len(blocks); i += 2 {
			if example, ok := strings.CutPrefix(blocks[i], "json\n"); ok && !json.Valid([]byte(example)) {
				t.Errorf("%s: invalid JSON example %q", name, example)
			}
		}
	}
}
