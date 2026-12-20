package models

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestJavaPatternWhitespace(t *testing.T) {
	const raw = `{"headers":{"X-Title":{"matches":"A\\h+B"}},"queryParameters":{"q":{"doesNotMatch":".*\\v.*"}},"bodyPatterns":[{"matches":"first\\Rsecond"}]}`
	var conditions RequestConditions
	if err := json.Unmarshal([]byte(raw), &conditions); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/?q=ok", nil)
	req.Header.Set("X-Title", "A\u2009B")
	if !conditions.MatchesRequestFields(req) || !conditions.MatchesBody([]byte("first\r\nsecond")) || conditions.MatchesBody([]byte("first\n\nsecond")) {
		t.Fatal("unexpected whitespace match")
	}
	req.URL.RawQuery = "q=row%E2%80%A8break"
	if conditions.MatchesRequestFields(req) {
		t.Fatal("doesNotMatch accepted Unicode line separator")
	}
	data, err := json.Marshal(conditions)
	if err != nil {
		t.Fatal(err)
	}
	var copy RequestConditions
	if err := json.Unmarshal(data, &copy); err != nil || !copy.MatchesBody([]byte("first\u0085second")) {
		t.Fatal(string(data), err)
	}
	path, err := NewURLPattern(`/a/\H+`, true)
	if err != nil || !path.Accepts("/a/test", "") || path.Accepts("/a/a\u00a0b", "") || path.PathMatches != `/a/\H+` {
		t.Fatal(path, err)
	}
}
