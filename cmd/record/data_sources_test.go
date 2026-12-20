package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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

func TestSourceCLIPull(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test")
	const data = "sku,qty\r\n\"box,1\",4\r\n"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error(r.Method)
		}
		switch r.URL.Path {
		case "/api/v1/data-sources/1/metadata":
			io.WriteString(w, `{"dataSource":{"id":1,"kind":"csv"}}`)
		case "/api/v1/data-sources/1/data":
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			io.WriteString(w, data)
		case "/api/v1/data-sources/2/metadata":
			io.WriteString(w, `{"dataSource":{"id":2,"kind":"database"}}`)
		case "/api/v1/data-sources/3/metadata":
			io.WriteString(w, `{"dataSource":{"id":3,"kind":"csv"}}`)
		case "/api/v1/data-sources/3/data":
			io.WriteString(w, "unexpected content")
		default:
			t.Error(r.URL)
		}
	}))
	defer s.Close()
	file := filepath.Join(t.TempDir(), "export", "stock.csv")
	var out bytes.Buffer
	pull := func(opts ...string) error {
		out.Reset()
		return runCommand(append([]string{"data-sources", "pull", "--api", s.URL}, opts...), &out, io.Discard)
	}
	if err := pull("1"); err != nil || out.String() != data {
		t.Fatal(err, out.String())
	}
	if err := pull("1", "-f", file); err != nil || out.Len() != 0 {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != data {
		t.Fatal(err, string(got))
	}
	if err := os.WriteFile(file, []byte("mine"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, opts := range [][]string{{}, {"1", "-f", file}, {"2"}, {"3", "--file", file, "--overwrite"}, {"1", "--overwrite"}, {"1", "-f", file, "--file", file}, {"../3"}, {"1", "2"}} {
		if err := pull(opts...); err == nil || out.Len() != 0 {
			t.Fatal(opts)
		}
		if got, err := os.ReadFile(file); err != nil || string(got) != "mine" {
			t.Fatal(err, string(got))
		}
	}
	if err := pull("--file="+file, "1", "--overwrite"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != data {
		t.Fatal(err, string(got))
	}
}

func TestSourceCLIPush(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test")
	var writes atomic.Int32
	const csv = "sku,qty\n\"box,1\",4\n"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("missing token")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/data-sources/1/metadata":
			io.WriteString(w, `{"dataSource":{"id":1,"kind":"csv"}}`)
		case "GET /api/v1/data-sources/2/metadata":
			io.WriteString(w, `{"dataSource":{"id":2,"kind":"database"}}`)
		case "PUT /api/v1/data-sources/1":
			var change map[string]any
			if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&change) != nil || change["contents"] != csv || change["column_types"] != nil || change["name"] != nil {
				t.Error(change)
			}
			writes.Add(1)
			w.WriteHeader(204)
		default:
			t.Error(r.URL)
		}
	}))
	defer s.Close()
	dir := t.TempDir()
	file := filepath.Join(dir, "stock.csv")
	if err := os.WriteFile(file, []byte(csv), 0600); err != nil {
		t.Fatal(err)
	}
	push := func(input string, opts ...string) error {
		return dataSourcesCommand(context.Background(), append([]string{"push", "--api", s.URL}, opts...), strings.NewReader(input), io.Discard, io.Discard)
	}
	if err := push(csv, "1"); err != nil {
		t.Fatal(err)
	}
	if err := runCommand([]string{"data-sources", "push", "1", "--file", file, "--api", s.URL}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "a,A\n1,2\n", "x,y\n1\n", strings.Repeat("x", (2<<20)+1), "\xff"} {
		if err := push(bad, "1"); err == nil {
			t.Fatal("accepted bad CSV")
		}
	}
	for _, args := range [][]string{{"2"}, {"1", "--overwrite"}, {"-f", dir, "1"}, {"1", "-f", file, "--file", file}} {
		if err := push(csv, args...); err == nil {
			t.Fatal(args)
		}
	}
	if writes.Load() != 2 {
		t.Fatal(writes.Load())
	}
}

func TestSourceCLIPushDelimiter(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test")
	t.Setenv("WMC_DATA_SOURCES_PUSH_DELIMITER", "")
	t.Setenv("WMC_VALUES_CONFIG_FILE", writeManifest(t, "data_sources:\n  push:\n    delimiter: ';'\n"))
	writes := make(chan string, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/data-sources/1/metadata":
			io.WriteString(w, `{"dataSource":{"id":1,"kind":"csv"}}`)
		case "PUT /api/v1/data-sources/1":
			var change map[string]any
			if json.NewDecoder(r.Body).Decode(&change) != nil || change["column_types"] != nil || change["name"] != nil {
				t.Error(change)
			}
			content, _ := change["contents"].(string)
			writes <- content
			w.WriteHeader(204)
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	push := func(raw string, args ...string) error {
		return dataSourcesCommand(context.Background(), append([]string{"push", "--api", srv.URL, "1"}, args...), strings.NewReader(raw), io.Discard, io.Discard)
	}
	check := func(want string, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-writes:
			if got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		default:
			t.Fatal("missing upload")
		}
	}
	check("ID,Name\n01,\"Tea, hot\"\n02,\"line\nbreak\"\n", push("\uFEFFID;Name\r\n01;Tea, hot\r\n02;\"line\r\nbreak\"\r\n"))
	t.Setenv("WMC_DATA_SOURCES_PUSH_DELIMITER", "tab")
	check("ID,Name\n01,\"Tea, hot\"\n", push("ID\tName\n01\tTea, hot\n"))
	root := t.TempDir()
	writePlayback(t, root, "stock.txt", "ID⋮Name\n7⋮\"Green⋮tea\"\n")
	check("ID,Name\n7,Green⋮tea\n", push("", "--delimiter=⋮", "--file", filepath.Join(root, "stock.txt")))
	check("id\n\"\"\n", push("id\n\"\"\n", "--delimiter=;"))
	check("ID,Name\r\n1,X", push("ID,Name\r\n1,X", "--delimiter=,"))
	for _, delimiter := range []string{"", "||", "\"", "\r", "\n", "\x00", "\ufffd"} {
		if err := push("id\n1\n", "--delimiter="+delimiter); err == nil {
			t.Errorf("accepted delimiter %q", delimiter)
		}
	}
	for _, bad := range []string{"id;name\n1", "id;name\n\"open", "id;ID\n1;2", "id;name\n1;\xff", "id;name\n1;" + strings.Repeat(",", (2<<20)-11)} {
		if err := push(bad, "--delimiter=;"); err == nil {
			t.Error("invalid CSV uploaded")
		}
	}
	if len(writes) != 0 {
		t.Fatal("unexpected uploads", len(writes))
	}
}
