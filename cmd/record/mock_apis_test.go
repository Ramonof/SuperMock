package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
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

func TestMockAPICreateCLI(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test-create")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer test-create" || r.Header.Get("Content-Type") != "application/json" {
			t.Error(r.Method, r.URL)
		}
		switch r.URL.Path {
		case "/api/v1/mock-apis":
			if string(body) != `{"mockApi":{"hostname":"shop","name":"Shop API"}}` {
				t.Error(string(body))
			}
			w.WriteHeader(201)
			io.WriteString(w, `{"mockApi":{"id":"7","name":"Shop API","hostname":"shop","host":"shop.mock.localhost"}}`)
		case "/api/v1/projects":
			if string(body) != `{"name":"Shop API"}` {
				t.Error(string(body))
			}
			io.WriteString(w, `{"id":7,"name":"Shop API"}`)
		default:
			t.Error(r.URL)
		}
	}))
	defer server.Close()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "HTTP base path: /projects/7"},
		{[]string{"--type=Unstructured"}, "/projects/7"},
		{[]string{"-t", "gRPC"}, "x-project-id: 7"},
		{[]string{"--type=GraphQL", "-o", "SHOP"}, "HTTP host: shop.mock.localhost"},
		{[]string{"--hostname=shop"}, "HTTP host: shop.mock.localhost"},
	} {
		var out bytes.Buffer
		err := runCommand(append([]string{"mock-apis", "create", "Shop API", "--api", server.URL}, tc.args...), &out, io.Discard)
		if err != nil || !strings.Contains(out.String(), tc.want) {
			t.Fatal(out.String(), err)
		}
	}
}

func TestMockAPICreateRejectsBadFlags(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") }))
	defer server.Close()
	for _, args := range [][]string{nil, {" "}, {"one", "two"}, {"one", "--type=Soap"}, {"one", "--hostname=outside.example"}} {
		if err := runCommand(append([]string{"mock-apis", "create", "--api", server.URL}, args...), io.Discard, io.Discard); err == nil {
			t.Fatal(args)
		}
	}
}

func TestMockAPIDeleteCLI(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test-delete")
	var reads, deletes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-delete" {
			t.Error("missing credential")
		}
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET /api/v1/mock-apis/7":
			reads.Add(1)
			io.WriteString(w, `{"mockApi":{"id":"7","name":"Shop\u001b"}}`)
		case "GET /api/v1/mock-apis/8":
			io.WriteString(w, `{"mockApi":{"id":"7","name":"Wrong"}}`)
		case "DELETE /api/v1/mock-apis/7":
			deletes.Add(1)
			w.WriteHeader(204)
		case "DELETE /api/v1/mock-apis/9":
			http.Error(w, "test-delete", 403)
		default:
			t.Error(r.Method, r.URL)
		}
	}))
	defer server.Close()
	call := func(answer string, ok bool, args ...string) {
		t.Helper()
		var out, prompt bytes.Buffer
		err := mockAPIsCommand(context.Background(), append([]string{"delete", "--api", server.URL}, args...), strings.NewReader(answer), &out, &prompt)
		if (err == nil) != ok || ok && out.String() != "Deleted mock API 7\n" || !ok && out.Len() != 0 {
			t.Fatal(args, out.String(), err)
		}
		if strings.Contains(prompt.String(), "\x1b") || err != nil && strings.Contains(err.Error(), "test-delete") {
			t.Fatal("unsafe diagnostics")
		}
		if len(args) == 1 && args[0] == "7" && !strings.Contains(prompt.String(), "Shop") {
			t.Fatal("project not shown")
		}
	}
	for _, answer := range []string{"", "no\n", "y\n", "yes please\n"} {
		call(answer, false, "7")
	}
	for _, id := range []string{"0", "-1", "7?force", "7/../8", "2147483648"} {
		call("yes", false, "--force", id)
	}
	call("yes", false, "8")
	call("yes", false, "7", "8")
	call("", false, "--force", "9")
	if deletes.Load() != 0 {
		t.Fatal("unexpected deletion")
	}
	call("YES\r\n", true, "7")
	call("", true, "7", "--force")
	call("", true, "-f", "7")
	if reads.Load() != 5 || deletes.Load() != 3 {
		t.Fatal(reads.Load(), deletes.Load())
	}
}
