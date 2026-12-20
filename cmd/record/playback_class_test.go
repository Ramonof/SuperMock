package main

import (
	"encoding/json"
	"fmt"
	"testing"
)

type patternCase struct {
	pattern string
	yes, no []string
}

// Run each fixture through the same YAML loader and HTTP endpoints, with
// Standalone as an independent reference for the native matcher.
func checkRunnerPatterns(t *testing.T, java bool, cases []patternCase) {
	t.Helper()
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", `services:
  shop: {port: -1}
  other: {port: -1}
`)
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	var mappings []any
	for i, tc := range cases {
		mappings = append(mappings, map[string]any{
			"request": map[string]any{
				"method": "POST", "urlPath": fmt.Sprintf("/test/%d", i),
				"bodyPatterns": []any{map[string]string{"matches": tc.pattern}},
			},
			"response": map[string]any{"status": 201, "body": "matched"},
		})
	}
	bundle, err := json.Marshal(map[string]any{"mappings": mappings})
	if err != nil {
		t.Fatal(err)
	}
	writePlayback(t, dir, "shop/stub-mappings.yaml", string(bundle))
	var base string
	if java {
		_, routes := startExtensionFixture(t, dir)
		base = routes["Serving shop"]
	} else {
		base = startPlayback(t, 2, "--wiremock-dir", dir)["shop"]
	}
	for i, tc := range cases {
		path := fmt.Sprintf("%s/test/%d", base, i)
		t.Run(tc.pattern, func(t *testing.T) {
			for _, v := range tc.yes {
				if got := playbackRequest(t, "POST", path, v, 201); got != "matched" {
					t.Fatal(v, got)
				}
			}
			for _, v := range tc.no {
				playbackRequest(t, "POST", path, v, 404)
			}
		})
	}
}

var classPatterns = []patternCase{
	{`[a-z&&[^aeiou]]+`, []string{"rhythm", "bc"}, []string{"vowel", "a", "x]"}},
	{`[a-d[m-p]]{2}`, []string{"ao", "bd"}, []string{"ar", "m]"}},
	{`[a-z&&d-f]+`, []string{"def"}, []string{"&", "abc"}},
	{`[\p{L}&&[^\p{Lu}]]+`, []string{"привет", "茶"}, []string{"Ab", "Я"}},
	{`(?i:[a-z&&[^b]])[0-9&&[^5]]`, []string{"A2", "z0"}, []string{"B2", "a5"}},
}

func TestPlaybackJavaClasses(t *testing.T)         { checkRunnerPatterns(t, false, classPatterns) }
func TestRunnerExtensionsJavaClasses(t *testing.T) { checkRunnerPatterns(t, true, classPatterns) }
