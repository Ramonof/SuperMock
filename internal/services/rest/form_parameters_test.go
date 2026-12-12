package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestFormParameterSelection(t *testing.T) {
	var mapping wireMapping
	err := json.Unmarshal([]byte(`{"request":{"urlPath":"/submit","method":"POST","formParameters":{"sku":{"and":[{"contains":"A+"},{"matches":"A[+] B"}]},"note":{"equalTo":""},"skip":{"absent":true}}},"response":{"body":"{{{request.body}}}","transformers":["response-template"],"status":201}}`), &mapping)
	if err != nil {
		t.Fatal(err)
	}
	stub, err := mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	if !stub.HasBodyPatterns() || stub.RequestConditions.Count() != 3 {
		t.Fatal(stub)
	}
	store := &testStore{stubs: []models.RestStub{stub}}
	service := newTestService(store)
	const form = "application/x-www-form-urlencoded"
	const valid = "note=&sku=no&sku=A%2B+B"
	for _, tc := range []struct {
		content, body string
		status        int
	}{
		{form + "; charset=UTF-8", valid, 201}, {form, valid + "&skip=", 404},
		{form, "sku=A%2B+B", 404}, {form, "note=", 404}, {form, valid + "&bad=%GG", 404},
		{"text/plain", valid, 404}, {"", valid, 404}, {form, strings.Repeat("x", 1<<20+1), 413},
	} {
		r := httptest.NewRequest("POST", "/projects/1/submit?note=&sku=A%2B+B", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", tc.content)
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		if w.Code != tc.status || (tc.status == 201 && w.Body.String() != tc.body) {
			t.Fatalf("media=%q status=%d want %d", tc.content, w.Code, tc.status)
		}
	}
}
