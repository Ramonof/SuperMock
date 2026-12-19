package rest

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestWireMockRootPathRoundTrip(t *testing.T) {
	input := []byte(`{"request":{"method":"GET","urlPath":"/","queryParameters":{"q":{"equalTo":"test"}}},"response":{"status":202}}`)
	for range 2 {
		stub, err := ParseWireStub(input, 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		service := newTestService(&testStore{stubs: []models.RestStub{stub}})
		for target, want := range map[string]int{"/?q=test": 202, "/?q=test&extra=a": 202, "/": 404, "/?q=other": 404, "/other?q=test": 404, "//?q=test": 404} {
			w := httptest.NewRecorder()
			service.ServeStub(w, httptest.NewRequest("GET", "/projects/1"+target, nil))
			if w.Code != want {
				t.Fatal(target, w.Code, w.Body.String())
			}
		}
		input, err = WireStubJSON(stub)
		var out wireMapping
		if err != nil || json.Unmarshal(input, &out) != nil || out.Request == nil || out.Request.Path != "/" || out.Request.PathPattern != "" || out.Request.Pattern != "" {
			t.Fatal(string(input), err)
		}
	}
}
