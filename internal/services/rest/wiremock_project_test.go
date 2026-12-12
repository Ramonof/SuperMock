package rest

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
)

type wireTestFile struct{ name, contents string }

func importWireTestFiles(t *testing.T, files []wireTestFile, folder bool) (*testStore, *httptest.ResponseRecorder) {
	t.Helper()
	var body bytes.Buffer
	contentType := "application/zip"
	if folder {
		w := multipart.NewWriter(&body)
		contentType = w.FormDataContentType()
		for _, f := range files {
			part, err := w.CreateFormFile(f.name, "file")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := part.Write([]byte(f.contents)); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	} else {
		w := zip.NewWriter(&body)
		for _, f := range files {
			part, err := w.Create(f.name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := part.Write([]byte(f.contents)); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest("POST", "/", &body)
	req.Header.Set("Content-Type", contentType)
	out := httptest.NewRecorder()
	store := &testStore{}
	newTestService(store).ImportWireMock(out, mux.SetURLVars(req, map[string]string{"project_id": "7"}))
	return store, out
}

func TestWireProjectImportsFileBodies(t *testing.T) {
	const template = "Hello {{request.method}}\r\n"
	const binary = "\x00\xff\x01"
	for _, folder := range []bool{true, false} {
		for _, root := range []string{"", "project/"} {
			files := []wireTestFile{
				{root + "mappings/nested/2.json", `{"request":{"urlPath":"/image"},"response":{"status":201,"headers":{"Content-Type":"image/png"},"bodyFileName":"assets/icon.png"}}`},
				{root + "mappings/1.json", `{"mappings":[{"request":{"urlPath":"/hello"},"response":{"bodyFileName":"hello.txt","transformers":["response-template"]}},{"request":{"urlPath":"/empty"},"response":{"bodyFileName":"empty.txt"}}]}`},
				{root + "__files/hello.txt", template}, {root + "__files/empty.txt", ""}, {root + "__files/assets/icon.png", binary},
				{root + "__files/mappings/unused.json", "ordinary body file"}, {root + "README.md", "not a mapping"},
			}
			store, out := importWireTestFiles(t, files, folder)
			if out.Code != 200 || store.batchCalls != 1 || len(store.saved) != 3 {
				t.Fatal(folder, root, out.Code, out.Body.String())
			}
			text, empty, image := store.saved[0], store.saved[1], store.saved[2]
			if text.Type != "template" || text.ResponseBody != template || empty.Type != "text" || empty.ResponseBody != "" ||
				image.Type != "base64" || image.ResponseBody != base64.StdEncoding.EncodeToString([]byte(binary)) ||
				image.ResponseStatus != 201 || image.ResponseHeaders != `{"Content-Type":"image/png"}` || image.ProjectId != 7 {
				t.Fatal(store.saved)
			}
		}
	}
}

func TestWireProjectErrorsPrecedeBatchWrite(t *testing.T) {
	const good = `{"request":{"urlPath":"/good"},"response":{"bodyFileName":"ok"}}`
	const other = `{"request":{"urlPath":"/other"},"response":%s}`
	for _, tc := range []struct {
		name  string
		extra wireTestFile
		code  int
	}{
		{"missing body", wireTestFile{"mappings/b.json", fmt.Sprintf(other, `{"bodyFileName":"missing"}`)}, 400},
		{"dynamic file", wireTestFile{"mappings/b.json", fmt.Sprintf(other, `{"bodyFileName":"{{request.method}}"}`)}, 400},
		{"mixed bodies", wireTestFile{"mappings/b.json", fmt.Sprintf(other, `{"bodyFileName":"ok","jsonBody":{}}`)}, 400},
		{"invalid mapping", wireTestFile{"mappings/b.json", "{}x"}, 400},
		{"duplicate file", wireTestFile{"__files/ok", "again"}, 400},
		{"multiple projects", wireTestFile{"second/mappings/b.json", good}, 400},
		{"duplicate route", wireTestFile{"mappings/b.json", good}, 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, folder := range []bool{true, false} {
				store, out := importWireTestFiles(t, []wireTestFile{{"mappings/a.json", good}, {"__files/ok", "OK"}, tc.extra}, folder)
				if out.Code != tc.code || store.batchCalls != 0 {
					t.Fatal(folder, out.Code, out.Body.String())
				}
			}
		})
	}
}
