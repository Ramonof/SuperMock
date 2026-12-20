package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestFindMappingsByMetadata(t *testing.T) {
	store := &testStore{}
	for i, raw := range []string{`{"outer":{"inner":42},"team":"ops","tags":["blue","red"]}`, `{"team":"ops"}`, `{"team":"other"}`, `{}`} {
		var meta models.StubMetadata
		if err := json.Unmarshal([]byte(raw), &meta); err != nil {
			t.Fatal(err)
		}
		stub := models.RestStub{ID: 4 - i, ProjectId: 7, Name: "stock", Path: "/items", Method: "GET", Type: "text", ResponseBody: "ok", RequestConditions: &models.RequestConditions{Metadata: meta}}
		if i == 3 {
			stub.RequestConditions = nil
		}
		store.stubs = append(store.stubs, stub)
	}
	s := newTestService(store)
	find := func(pattern string, status int) string {
		t.Helper()
		r := mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(pattern)), map[string]string{"project_id": "7"})
		w := httptest.NewRecorder()
		s.FindMappingsByMetadata(w, r)
		if w.Code != status {
			t.Fatal(pattern[:min(len(pattern), 120)], w.Code, w.Body.String())
		}
		if status != 200 {
			return ""
		}
		var result struct {
			Meta     struct{ Total int }
			Mappings []wireMapping
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Mappings == nil || len(result.Mappings) != result.Meta.Total || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Body.String(), err)
		}
		var ids []string
		for _, m := range result.Mappings {
			if m.Response == nil || *m.Response.Body != "ok" || m.ID != "1" && m.Metadata == nil {
				t.Fatal(m)
			}
			ids = append(ids, m.ID)
		}
		return strings.Join(ids, ",")
	}
	for pattern, want := range map[string]string{
		`{"matchesJsonPath":{"expression":"$.outer","equalToJson":"{ \"inner\": 42 }"}}`: "4",
		`{"matchesJsonPath":{"expression":"$.team","equalTo":"ops"}}`:                    "3,4",
		`{"matchesJsonPath":"$.tags[?(@ == 'blue')]"}`:                                   "4",
		`{"equalToJson":{"team":"ops"},"ignoreExtraElements":true}`:                      "3,4",
		`{"absent":true}`:              "1",
		`{"not":{"contains":"other"}}`: "3,4",
		`{"and":[{"contains":"ops"},{"matchesJsonPath":"$.outer"}]}`: "4",
		`{"matchesJsonPath":"$.missing"}`:                            "",
	} {
		if got := find(pattern, 200); got != want {
			t.Fatalf("%s: got %s want %s", pattern, got, want)
		}
	}
	for _, bad := range []string{"", `null`, `{}`, `{"contains":"a","contains":"b"}`, `{"matchesJsonPath":{"expression":"$.a","expression":"$.b"}}`, `{"matchesJsonPath":"bad"}`, `{"contains":"x"}{}`, `{"unknown":1}`} {
		find(bad, 400)
	}
	find(strings.Repeat(" ", (1<<20)+1), 413)
	store.stubs[2].Type = "javascript"
	find(`{"contains":"other"}`, 422)
	if got := find(`{"contains":"blue"}`, 200); got != "4" {
		t.Fatal(got)
	}
}
