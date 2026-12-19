package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"SuperStub/internal/services/rest"
)

func TestMCPGuidesAndExamples(t *testing.T) {
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) { t.Error("documentation must be local", r.URL) }, "--read-only")
	for name, count := range map[string]int{"stub_creation": 1, "stateful_stubbing": 2, "api_crawling": 0, "data_driven_stubbing": 1, "validating_and_fixing": 0} {
		got := s.call("look_up_documentation", map[string]any{"document": name}, false)
		var guide helpArticle
		if err := json.Unmarshal([]byte(got), &guide); err != nil || guide.Title == "" || guide.Text == "" || len(guide.Mappings) != count {
			t.Fatal(name, got, err)
		}
		for i, m := range guide.Mappings {
			stub, err := rest.ParseWireStub([]byte(m), 1, i+1)
			if err != nil {
				t.Fatal(name, m, err)
			}
			if name == "data_driven_stubbing" && (stub.CSVBinding() == nil || stub.CSVBinding().Name != "stock") {
				t.Fatal(stub)
			}
			if name == "stateful_stubbing" && stub.RequestConditions.Scenario.Required != []string{"Started", "Complete"}[i] {
				t.Fatal(stub)
			}
		}
		if name == "api_crawling" {
			args := strings.Fields(strings.Split(strings.Split(guide.Text, "supermock ")[1], ". Направьте")[0])
			if _, err := parseOptions(args, io.Discard); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, name := range []string{"../.env", "http://example.org", "missing"} {
		s.call("look_up_documentation", map[string]any{"document": name}, true)
	}
}
