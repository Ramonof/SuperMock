package rest

import (
	"encoding/json"
	"github.com/gorilla/mux"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestImportHARPostBodies(t *testing.T) {
	entry := func(postData, response string) string {
		return `{"request":{"method":"POST","url":"https://example.test/orders","postData":` + postData + `},"response":{"status":200,"content":{"text":"` + response + `"}}}`
	}
	a := entry(`{"text":"{\"id\":1}"}`, "one")
	b := entry(`{"text":"{\"id\":2}"}`, "two")
	form := entry(`{"mimeType":"application/x-www-form-urlencoded","params":[{"name":"tag","value":"A+ B"},{"name":"tag","value":"C"}]}`, "form")
	binary := entry(`{"encoding":"base64","text":"AP8="}`, "bytes")
	for _, tc := range []struct {
		entries string
		status  int
	}{
		{strings.Join([]string{a, b, form, binary}, ","), 200},
		{a + "," + a, 409},
		{a + "," + entry(`{"encoding":"base64","text":"%%%"}`, "bad"), 400},
		{a + "," + entry(`{"mimeType":"multipart/form-data","params":[{"name":"f","fileName":"a.bin"}]}`, "bad"), 400},
		{strings.Replace(a, `"postData":{"text":"{\"id\":1}"}`, `"bodySize":8`, 1), 400},
	} {
		store := &testStore{}
		service := newTestService(store)
		req := mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(`{"log":{"entries":[`+tc.entries+`]}}`)), map[string]string{"project_id": "1"})
		w := httptest.NewRecorder()
		service.ImportHAR(w, req)
		if w.Code != tc.status || w.Code != 200 && store.batchCalls != 0 {
			t.Fatal(w.Code, w.Body.String(), store.batchCalls)
		}
		if w.Code != 200 {
			continue
		}
		var result map[string]int
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result["imported"] != 4 {
			t.Fatal(w.Body.String(), err)
		}
		store.stubs = store.saved
		for body, want := range map[string]string{`{ "id":1.0 }`: "one", `{"id":2}`: "two", "tag=A%2B+B&tag=C": "form", "\x00\xff": "bytes", "other": ""} {
			out := httptest.NewRecorder()
			service.ServeStub(out, httptest.NewRequest("POST", "/projects/1/orders", strings.NewReader(body)))
			if want == "" && out.Code != 404 || want != "" && (out.Code != 200 || out.Body.String() != want) {
				t.Fatal(body, out.Code, out.Body.String())
			}
		}
	}
}

func TestImportHAR(t *testing.T) {
	entry := `{"request":{"method":"GET","url":"https://example.test/photo?size=2"},"response":{"status":201,"content":{"encoding":"base64","mimeType":"image/png","text":"aGk="}}}`
	for _, tc := range []struct {
		name, entries string
		status        int
	}{
		{"binary", entry, 200}, {"duplicate", entry + "," + entry, 409}, {"invalid second entry", entry + ",{}", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &testStore{}
			req := httptest.NewRequest("POST", "/", strings.NewReader(`{"log":{"entries":[`+tc.entries+`]}}`))
			req = mux.SetURLVars(req, map[string]string{"project_id": "9"})
			w := httptest.NewRecorder()
			newTestService(store).ImportHAR(w, req)
			if w.Code != tc.status {
				t.Fatal(w.Code, w.Body.String())
			}
			if tc.status != 200 {
				if store.batchCalls != 0 {
					t.Fatal("partial import")
				}
				return
			}
			if len(store.saved) != 1 {
				t.Fatal(store.saved)
			}
			s := store.saved[0]
			if s.ProjectId != 9 || s.Path != "/photo" || s.QueryParams != `{"size":"2"}` || s.ResponseStatus != 201 || s.Type != "base64" || s.ResponseBody != "aGk=" {
				t.Fatal(s)
			}
		})
	}
}
