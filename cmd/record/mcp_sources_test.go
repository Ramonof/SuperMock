package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestMCPSourceDirectory(t *testing.T) {
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error(r.Method)
		}
		switch r.URL.Path {
		case "/api/v1/data-sources":
			if r.URL.RawQuery != "limit=2&page=3&q=red%26blue" {
				t.Error(r.URL.RawQuery)
			}
			fmt.Fprint(w, `{"dataSources":[{"id":7,"projectId":3,"name":"Red&Blue","kind":"csv","role":"viewer"}],"meta":{"total":5,"page":3}}`)
		case "/api/v1/data-sources/7/metadata":
			fmt.Fprint(w, `{"dataSource":{"id":7,"projectId":3,"kind":"csv","version":2,"rowCount":1,"rows":["private-token"],"password":"private-token"}}`)
		case "/api/v1/data-sources/7/data":
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			fmt.Fprint(w, "size\r\n7\r\n")
		case "/api/v1/data-sources/8/data":
			fmt.Fprint(w, "private-token")
		case "/api/v1/data-sources/9/data":
			w.Header().Set("Content-Type", "text/csv")
			fmt.Fprint(w, strings.Repeat("x", models.MaxCSVBytes+1))
		default:
			t.Error(r.URL)
		}
	}, "--read-only")
	got := s.call("list_data_sources", map[string]any{"q": "red&blue", "limit": 2, "page": 3}, false)
	if !strings.Contains(got, `"id":"7"`) || !strings.Contains(got, `"total":5`) || !strings.Contains(got, `"type":"CSV"`) {
		t.Fatal(got)
	}
	in := map[string]any{"dataSourceId": "7"}
	got = s.call("get_data_source", in, false)
	if !strings.Contains(got, `"rowCount":1`) || !strings.Contains(got, `"id":"7"`) {
		t.Fatal(got)
	}
	if got := s.call("get_data_source_data", in, false); got != `{"csvData":"size\r\n7\r\n"}` {
		t.Fatal(got)
	}
	for _, id := range []string{"8", "9", "0", "../users", "2147483648"} {
		s.call("get_data_source_data", map[string]any{"dataSourceId": id}, true)
	}
	for _, q := range []map[string]any{{"page": 0}, {"limit": 101}, {"q": strings.Repeat("a", 513)}} {
		s.call("list_data_sources", q, true)
	}
}
