package models

import (
	"strings"
	"testing"
)

func TestEnvironmentProjectNames(t *testing.T) {
	for _, req := range []EnvironmentRequest{
		{"../stage", map[string]string{"a": "Test"}},
		{"", map[string]string{"a": "Test"}},
		{"prod", nil},
		{"prod", map[string]string{"a": " X ", "b": "X"}},
		{"prod", map[string]string{" ": "X"}},
		{"prod", map[string]string{"a": "\n"}},
		{"prod", map[string]string{"a": strings.Repeat("x", 513)}},
	} {
		if _, err := req.ProjectNames(); err == nil {
			t.Fatal(req)
		}
	}
	req := EnvironmentRequest{"qa_1-test", map[string]string{"billing": "  Платежи "}}
	names, err := req.ProjectNames()
	if err != nil || names["billing"] != "Платежи [qa_1-test]" {
		t.Fatal(names, err)
	}
}
