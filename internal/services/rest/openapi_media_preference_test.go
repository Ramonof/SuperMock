package rest

import (
	"net/http/httptest"
	"testing"
)

func TestContractSelectsWeightedResponseMedia(t *testing.T) {
	const doc = `openapi: 3.0.3
info: {title: Media, version: '1'}
paths:
  /item:
    get:
      responses:
        200:
          description: Stock
          headers:
            Vary: {schema: {type: string}, example: Origin}
          content:
            application/json: {example: {count: 1}}
            text/plain: {example: stock}
`
	stubs, err := compileOpenAPIStubs([]byte(doc), 1, true, true)
	if err != nil || len(stubs) != 2 {
		t.Fatal(stubs, err)
	}
	for i := range stubs {
		m, err := mappingFromStub(stubs[i])
		if err != nil {
			t.Fatal(err)
		}
		stubs[i], err = m.stub(1)
		if err != nil {
			t.Fatal(err)
		}
		stubs[i].ID = i + 1
	}
	service := newTestService(&testStore{stubs: stubs})
	for _, tc := range []struct {
		accept []string
		status int
		body   string
	}{
		{nil, 200, `{"count":1}`},
		{[]string{"text/plain;q=0.9, application/json;q=0.2"}, 200, "stock"},
		{[]string{"text/*;q=0.7", "application/*;q=0.8"}, 200, `{"count":1}`},
		{[]string{"*/*;q=1, application/json;q=0"}, 200, "stock"},
		{[]string{"application/json;q=0, text/plain;q=0"}, 404, ""},
		{[]string{"image/png"}, 404, ""},
	} {
		r := httptest.NewRequest("GET", "/projects/1/item", nil)
		for _, h := range tc.accept {
			r.Header.Add("Accept", h)
		}
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		if w.Code != tc.status || tc.status == 200 && (w.Body.String() != tc.body || w.Header().Get("Vary") != "Origin, Accept") {
			t.Fatalf("%+v: %d %s %v", tc, w.Code, w.Body, w.Header())
		}
	}
}
