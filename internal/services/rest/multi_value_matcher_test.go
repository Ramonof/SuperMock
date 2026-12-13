package rest

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestWireMockMultiValueFieldsRoundTripAndSelectStub(t *testing.T) {
	var m wireMapping
	if err := json.Unmarshal([]byte(`{"name":"multiple values","request":{"method":"GET","urlPath":"/filter","queryParameters":{"id":{"hasExactly":[{"matches":"[0-9]+"},{"equalTo":"1"}]}},"headers":{"X-Category":{"includes":[{"equalTo":"NEW","caseInsensitive":true},{"contains":"blue"}]}}},"response":{"body":"filtered"}}`), &m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	out, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var restored wireMapping
	if err = json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	stub, err = restored.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	svc := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for _, tc := range []struct {
		query  string
		tags   []string
		status int
	}{
		{"id=1&id=2", []string{"bluebird", "other", "new"}, 200},
		{"id=2&id=1", []string{"new", "blue"}, 200},
		{"id=2&id=1&id=3", []string{"new", "blue"}, 404},
		{"id=2", []string{"new", "blue"}, 404},
		{"id=2&id=1", []string{"new"}, 404},
	} {
		r := httptest.NewRequest("GET", "/projects/1/filter?"+tc.query, nil)
		for _, tag := range tc.tags {
			r.Header.Add("X-Category", tag)
		}
		w := httptest.NewRecorder()
		svc.ServeStub(w, r)
		if w.Code != tc.status {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
}
