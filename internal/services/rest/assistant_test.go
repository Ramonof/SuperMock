package rest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

func TestAssistantDraft(t *testing.T) {
	var response string
	var calls int
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Model, Input string
			Store        *bool
			Text         struct {
				Format struct {
					Type   string
					Strict bool
				}
			}
		}
		if r.Header.Get("Authorization") != "Bearer server-secret" || r.Header.Get("Cookie") != "" || r.URL.Path != "/v1/responses" || r.Method != "POST" ||
			json.NewDecoder(r.Body).Decode(&req) != nil || req.Input != "example" || req.Model != "configured-model" || req.Store == nil || *req.Store || req.Text.Format.Type != "json_schema" || !req.Text.Format.Strict {
			t.Error("incorrect model request")
		}
		if response == "fail" {
			http.Error(w, "internal server-secret", 500)
			return
		}
		encoded, _ := json.Marshal(response)
		fmt.Fprintf(w, `{"status":"completed","output":[{"type":"reasoning"},{"type":"message","content":[{"type":"output_text","text":%s}]}]}`, encoded)
	}))
	defer provider.Close()
	a := &assistant{endpoint: provider.URL + "/v1/responses", model: "configured-model", key: "server-secret", client: provider.Client(), pending: make(chan struct{}, 1)}
	call := func(body string, status int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/projects/17/assistant", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer browser-secret")
		req.Header.Set("Cookie", "private=1")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, req)
		if w.Code != status || strings.Contains(w.Body.String(), "secret") || status == 200 && !json.Valid(w.Body.Bytes()) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	const valid = `{"task":"stub","prompt":"example"}`
	call(`{"task":"stub","prompt":"example","provider":"elsewhere"}`, 400)
	call(`{"task":"delete","prompt":"example"}`, 400)
	a.pending <- struct{}{}
	call(valid, 429)
	<-a.pending
	if calls != 0 {
		t.Fatal(calls)
	}
	response = `{"name":"book","method":"GET","path":"/books/2","status":200,"body":"{}"}`
	call(valid, 200)
	response = `{"name":"books","path":"/books","request":"{}","identifier":"id","body":"{\"id\":1}"}`
	call(`{"task":"collection","prompt":"example"}`, 200)
	response = `{"name":"books","body":"id,title\n1,Example\n"}`
	call(`{"task":"csv","prompt":"example"}`, 200)
	for _, bad := range []string{"fail", `{"name":"book","method":"GET","path":"/books","status":200,"body":"{}","proxy":"https://bad"}`,
		`{"name":"book","method":"GET","path":"/../books","status":200,"body":"{}"}`, `{"name":"book","method":"GET","path":"/books","status":200,"body":"not JSON"}`} {
		response = bad
		call(valid, 502)
	}
	a.key = ""
	call(valid, 503)
	a.key = "k"
	a.endpoint = "http://provider.example"
	call(valid, 503)
}
func TestAssistantRequiresPrincipal(t *testing.T) {
	api := mux.NewRouter()
	registerAssistant(api, nil)
	w := httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest("POST", "/projects/1/assistant", nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
}
