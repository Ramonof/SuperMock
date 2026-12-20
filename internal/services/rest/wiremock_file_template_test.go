package rest

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

const fileProjectMapping = `{"mappings":[
 {"name":"localized","request":{"method":"GET","urlPath":"/page"},"response":{"status":201,"headers":{"X-Page":"{{request.query.lang}}"},"bodyFileName":"pages/{{request.query.lang}}/doc-{{request.query.id}}.txt","transformers":["response-template"],"transformerParameters":{"supermockFileNames":["pages/en/doc-1.txt","pages/fr/doc-2.txt"]}}},
 {"name":"raw","request":{"method":"GET","urlPath":"/raw"},"response":{"bodyFileName":"logo.bin","headers":{"X-Method":"{{request.method}}"},"transformers":["response-template"],"transformerParameters":{"disableBodyFileTemplating":true}}}
]}`

func TestWireProjectTemplatedFileRoundTrip(t *testing.T) {
	for _, folder := range []bool{true, false} {
		files := []wireTestFile{
			{"shop/mappings/pages.json", fileProjectMapping},
			{"shop/__files/pages/en/doc-1.txt", "Welcome {{request.query.name}}"},
			{"shop/__files/pages/fr/doc-2.txt", "Bonjour {{request.query.name}}"},
			{"shop/__files/logo.bin", "\x00\xff{{request.method}}"},
			{"shop/__files/pages/.hidden/doc-1.txt", "hidden"},
			{"shop/__files/pages/en/other.txt", "{{#if}}"},
			{"shop/__files/pages/en/doc-private.txt", "private"},
			{"shop/__files/pages/en/doc-1.txt.bak", "private"},
			{"shop/__files/other/doc-2.txt", "private"},
		}
		store, w := importWireTestFiles(t, files, folder)
		if w.Code != 200 || store.batchCalls != 1 || len(store.saved) != 2 {
			t.Fatal(folder, w.Code, w.Body)
		}
		snapshot, tag, err := wireSnapshot(store.saved)
		if err != nil || !bytes.Contains(snapshot, []byte("supermockBodyFiles")) || bytes.Contains(snapshot, []byte(".hidden")) || bytes.Contains(snapshot, []byte("other.txt")) || bytes.Contains(snapshot, []byte("bak")) || bytes.Contains(snapshot, []byte("doc-private")) {
			t.Fatal(string(snapshot), err)
		}
		mappings, err := decodeWireMappings(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		stubs, _, err := compileWireMappings(7, mappings)
		if err != nil {
			t.Fatal(err)
		}
		again, revision, err := wireSnapshot(stubs)
		if err != nil || tag != revision || !bytes.Equal(snapshot, again) {
			t.Fatal(string(snapshot), string(again), err)
		}
		service := newTestService(&testStore{stubs: stubs})
		for _, tc := range []struct {
			path                string
			status              int
			header, value, body string
		}{
			{"/page?lang=en&id=1&name=Joe", 201, "X-Page", "en", "Welcome Joe"},
			{"/page?lang=fr&id=2&name=Sam", 201, "X-Page", "fr", "Bonjour Sam"},
			{"/raw", 200, "X-Method", "GET", "\x00\xff{{request.method}}"},
			{"/page?lang=en&id=private", 500, "", "", ""},
			{"/page?lang=.hidden&id=1", 500, "", "", ""},
			{"/page?lang=..%2Fother&id=2", 500, "", "", ""},
		} {
			req := httptest.NewRequest("GET", "/projects/7"+tc.path, nil)
			result := httptest.NewRecorder()
			service.ServeStub(result, req)
			if result.Code != tc.status || tc.status < 400 && (result.Header().Get(tc.header) != tc.value || result.Body.String() != tc.body) || strings.Contains(result.Body.String(), "private") {
				t.Errorf("%s got %d %v %q", tc.path, result.Code, result.Header(), result.Body)
			}
		}
	}
}

func TestWireProjectRejectsInvalidFileTemplateBeforeWriting(t *testing.T) {
	for _, body := range []string{
		`{"bodyFileName":"pages/{{request.method}}.txt","transformers":["response-template"]}`,
		`{"bodyFileName":"pages/{{request.method}}.txt"}`,
		`{"bodyFileName":"pages/{{request.method}}.txt","transformers":["response-template"],"transformerParameters":{"supermockFileNames":["pages/GET.txt"]}}`,
		`{"bodyFileName":"pages/{{request.method}}.txt","transformers":["response-template"],"transformerParameters":{"supermockFileNames":["pages/POST.txt"]}}`,
		`{"bodyFileName":"pages/{{request.method}}.txt","transformers":["response-template"],"transformerParameters":{"supermockFileNames":[]}}`,
		`{"bodyFileName":"pages/{{request.method}}.bin","transformers":["response-template"]}`,
		`{"bodyFileName":"pages/{{request.method}}.txt","transformers":["response-template"],"transformerParameters":{"disableBodyFileTemplating":null}}`,
		`{"bodyFileName":"pages/{{request.method}}.txt","transformers":["response-template"],"transformerParameters":{"supermockBodyFiles":{"../private":"YQ=="}}}`,
		`{"bodyFileName":"pages/{{request.method}}.txt","transformers":["response-template"],"transformerParameters":{"supermockBodyFiles":{"other.txt":"YQ=="}}}`,
		`{"bodyFileName":"pages/{{request.method}}.txt","transformers":["response-template"],"transformerParameters":{"supermockBodyFiles":{"pages/GET.txt":null}}}`,
		`{"bodyFileName":"pages/{{request.method}}.txt","body":"x","transformers":["response-template"]}`,
		`{"body":"x","transformers":["response-template"],"transformerParameters":{"supermockBodyFiles":{"GET.txt":"YQ=="}}}`,
	} {
		store, w := importWireTestFiles(t, []wireTestFile{
			{"mappings/a.json", `{"request":{"urlPath":"/valid"},"response":{"body":"yes"}}`},
			{"mappings/b.json", `{"request":{"urlPath":"/page"},"response":` + body + `}`},
			{"__files/pages/GET.txt", "{{#if}}"},
		}, false)
		if w.Code != 400 || store.batchCalls != 0 {
			t.Errorf("%s: %d, %d writes %s", body, w.Code, store.batchCalls, w.Body)
		}
	}
}

func TestWireProjectFileTemplateWithRateLimit(t *testing.T) {
	var m wireMapping
	if err := json.Unmarshal([]byte(`{"request":{"urlPath":"/doc"},"response":{"bodyFileName":"{{request.method}}.txt","transformers":["response-template","rate-limit"],"transformerParameters":{"supermockBodyFiles":{"GET.txt":"YQ=="},"rateLimitName":"catalog"}}}`), &m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(1)
	if err != nil || stub.RateLimitName == nil || *stub.RateLimitName != "catalog" {
		t.Fatal(stub, err)
	}
	next, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	copy, err := next.stub(1)
	if err != nil || copy.ResponseBody != stub.ResponseBody || copy.RateLimitName == nil || *copy.RateLimitName != "catalog" {
		t.Fatal(copy, err)
	}
}

func TestWireProjectRequiresExplicitSelectionEvenForOneValidFile(t *testing.T) {
	store, w := importWireTestFiles(t, []wireTestFile{
		{"mappings/file.json", `{"request":{"urlPath":"/page"},"response":{"bodyFileName":"pages/{{request.method}}.txt","transformers":["response-template"]}}`},
		{"__files/pages/GET.txt", "valid"},
	}, false)
	if w.Code != 400 || store.batchCalls != 0 {
		t.Fatal(w.Code, store.batchCalls, w.Body)
	}
}
