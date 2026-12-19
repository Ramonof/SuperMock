package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSourceCLIList(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "local-test")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != "/api/v1/data-sources" || r.Header.Get("Authorization") != "Bearer local-test" {
			t.Error(r.Method, r.URL)
		}
		if q.Get("q") == "" {
			if q.Get("page") != "1" || q.Get("limit") != "20" {
				t.Error(q)
			}
		} else if q.Get("q") != "товар & 1" || q.Get("page") != "3" || q.Get("limit") != "2" {
			t.Error(q)
		}
		io.WriteString(w, `{"dataSources":[{"id":4,"name":"товар\t1\u001b","kind":"csv","projectId":3,"role":"read","secret":"omit"},{"id":8,"name":"Orders","kind":"database"}],"meta":{"page":3,"start":5,"end":6,"total":8,"totalPages":4}}`)
	}))
	defer s.Close()
	for _, opts := range [][]string{nil, {"--query", "товар & 1", "--page=3", "--limit=2", "-o", "json"}, {"--output=json"}} {
		var out bytes.Buffer
		if err := runCommand(append([]string{"data-sources", "list", "--api", s.URL}, opts...), &out, io.Discard); err != nil {
			t.Fatal(err)
		}
		got := out.String()
		if strings.Contains(got, "omit") || strings.ContainsAny(got, "\t\x1b") {
			t.Fatal(got)
		}
		if opts == nil {
			if strings.Join(strings.Fields(got), " ") != "ID NAME TYPE 4 товар 1 CSV 8 Orders DATABASE Showing 5-6 of 8 (page 3 of 4)" {
				t.Fatal(got)
			}
		} else if !strings.Contains(got, `"type":"DATABASE"`) || !strings.Contains(got, `"id":"4"`) || !strings.Contains(got, `"total":8`) {
			t.Fatal(got)
		}
	}
}
func TestSourceCLIInvalidListDoesNotCallAPI(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "local-test")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error(r.URL) }))
	defer s.Close()
	for _, option := range []string{"--limit=0", "--limit=101", "--page=0", "--page=1000001", "--output=yaml", "id", "--query=" + strings.Repeat("q", 513)} {
		if err := runCommand([]string{"data-sources", "list", "--api", s.URL, option}, io.Discard, io.Discard); err == nil {
			t.Fatal(option)
		}
	}
}
