package rest

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCSVUploadFormats(t *testing.T) {
	for _, tc := range []struct {
		method, media, body string
		valid               bool
	}{
		{"POST", "text/csv", "key\n001", true},
		{"POST", "application/json", `{"contents":"key\n001","column_types":{"key":{"type":"INTEGER"}}}`, true},
		{"PUT", "application/json; charset=utf-8", `{"column_types":{}}`, true},
		{"POST", "application/json", `{"column_types":{}}`, false},
		{"PUT", "application/json", `{}`, false},
		{"PUT", "application/json", `{"contents":"x"}{}`, false},
		{"PUT", "application/json", `{"column_types":{"key":{"type":"DATE","typo":"yyyy"}}}`, false},
	} {
		req := httptest.NewRequest(tc.method, "/csv", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", tc.media)
		change, err := readCSVChange(httptest.NewRecorder(), req)
		contents, types := change.Contents, change.Types
		if (err == nil) != tc.valid {
			t.Fatal(tc, err)
		}
		if !tc.valid {
			continue
		}
		if tc.method == "POST" && (contents == nil || *contents != "key\n001") {
			t.Fatal(contents)
		}
		if tc.method == "PUT" && (contents != nil || types == nil) {
			t.Fatal(contents, types)
		}
	}
}

func TestCSVRenameInput(t *testing.T) {
	for _, tc := range []struct {
		method, body string
		ok           bool
	}{
		{"PUT", `{"name":"stock-2"}`, true}, {"PUT", `{"name":"","contents":"k"}`, false},
		{"PUT", `{"name":"bad/name"}`, false}, {"POST", `{"name":"stock-2","contents":"k"}`, false},
	} {
		req := httptest.NewRequest(tc.method, "/csv", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		change, err := readCSVChange(httptest.NewRecorder(), req)
		if (err == nil) != tc.ok || tc.ok && (change.Name == nil || *change.Name != "stock-2") {
			t.Fatal(tc, err)
		}
	}
}
