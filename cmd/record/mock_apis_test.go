package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMockAPIListCLI(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test-list")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/api/v1/projects" || r.Header.Get("Authorization") != "Bearer test-list" {
			t.Error(r.Method, r.URL)
		}
		io.WriteString(w, `[{"id":11,"name":"Склад","private":"hidden"},{"id":8,"name":"Other"},{"id":3,"name":"склад\t1\u001b"}]`)
	}))
	defer server.Close()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "ID NAME 3 склад 1 8 Other 11 Склад Showing 3 of 3 (page 1)"},
		{[]string{"--limit=1", "--page=2", "--query=СКЛАД", "-o", "json"}, `{"limit":1,"mockApis":[{"id":"11","name":"Склад"}],"page":2,"total":2}`},
		{[]string{"--page=9999999", "--output=json"}, `{"limit":20,"mockApis":[],"page":9999999,"total":3}`},
	} {
		var out bytes.Buffer
		err := runCommand(append([]string{"mock-apis", "list", "--api", server.URL}, tc.args...), &out, io.Discard)
		if err != nil || strings.Join(strings.Fields(out.String()), " ") != tc.want || strings.ContainsAny(out.String(), "\t\x1b") {
			t.Fatal(out.String(), err)
		}
	}
}

func TestMockAPIListRejectsBadFlags(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") }))
	defer server.Close()
	for _, bad := range []string{"--limit=0", "--page=-1", "--output=csv", "extra"} {
		if err := runCommand([]string{"mock-apis", "list", "--api", server.URL, bad}, io.Discard, io.Discard); err == nil {
			t.Fatal(bad)
		}
	}
}
