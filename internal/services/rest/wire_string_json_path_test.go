package rest

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestWireStringJSONPathRoundTrip(t *testing.T) {
	var original wireMapping
	if err := json.Unmarshal([]byte(`{"request":{"method":"GET","url":"/","headers":{"Security-Context":{"matchesJsonPath":{"expression":"$.userId","equalTo":"usr_123"}}}},"response":{"status":200,"body":"matched"}}`), &original); err != nil {
		t.Fatal(err)
	}
	first, err := original.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	mapping, err := mappingFromStub(first)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(mapping)
	if err != nil {
		t.Fatal(err)
	}
	var decoded wireMapping
	if err = json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	stub, err := decoded.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	service := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for header, status := range map[string]int{`{"userId":"usr_123"}`: 200, `{"userId":"other"}`: 404, "not-json": 404} {
		r := httptest.NewRequest("GET", "/projects/1/", nil)
		r.Header.Set("Security-Context", header)
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		if w.Code != status {
			t.Fatal(header, w.Code, w.Body.String())
		}
	}
}
