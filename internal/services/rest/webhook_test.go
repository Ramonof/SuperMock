package rest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
)

func TestWebhookDeliversRequestStateSnapshot(t *testing.T) {
	type message struct{ method, path, body, header string }
	received := make(chan message, 4)
	release := make(chan struct{})
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		received <- message{r.Method, r.URL.RequestURI(), string(data), r.Header.Get("X-State")}
		<-release
		w.WriteHeader(http.StatusAccepted)
	}))
	defer target.Close()
	defer close(release)
	t.Setenv("SUPERMOCK_WEBHOOK_ORIGINS", target.URL)
	var stub models.RestStub
	if err := json.Unmarshal([]byte(`{"id":1,"name":"notify","method":"POST","path":"/save/{sku}","type":"template","response_body":"{{saved}}","request_conditions":{
		"stateOperations":[{"operation":"SET_VARIABLE","key":"saved","value":"{{jsonPath request.body '$.name'}}"},{"operation":"SET","key":"latest","value":"{{saved}}"}],
		"webhooks":[{"method":"{{originalRequest.headers.Callback}}","url":"`+target.URL+`/events/{{originalRequest.path.sku}}?state={{state 'latest'}}","headers":{"X-State":"{{saved}}"},"body":"{{originalRequest.body}}|{{state 'latest'}}|originalRequest.body","delay":{"type":"fixed","milliseconds":25}}]}}`), &stub); err != nil {
		t.Fatal(err)
	}
	if err := validateRestStub(stub); err != nil {
		t.Fatal(err)
	}
	store := &stateTestStore{testStore: &testStore{stubs: []models.RestStub{stub}}}
	s := New(nil, store, store, store, store)
	call := func(path, name string) {
		r := httptest.NewRequest("POST", "/projects/1/"+path, strings.NewReader(`{"name":"`+name+`"}`))
		r.Header.Set("Callback", "PATCH")
		w := httptest.NewRecorder()
		s.ServeStub(w, r)
		if name != "miss" && (w.Code != 200 || w.Body.String() != name) {
			t.Fatal(w.Code, w.Body)
		}
	}
	call("other", "miss")
	call("save/one", "first")
	call("save/two", "second")
	want := map[string]message{}
	for _, pair := range [][2]string{{"one", "first"}, {"two", "second"}} {
		name := pair[1]
		want[name] = message{"PATCH", "/events/" + pair[0] + "?state=" + name, `{"name":"` + name + `"}|` + name + "|originalRequest.body", name}
	}
	for range 2 {
		select {
		case got := <-received:
			if got != want[got.header] {
				t.Fatalf("unexpected callback: %+v", got)
			}
			delete(want, got.header)
		case <-time.After(3 * time.Second):
			t.Fatal("missing callback")
		}
	}
}

type failedCommitStore struct{ *stateTestStore }

func (s *failedCommitStore) WithDynamicState(_ context.Context, _ int, f func(models.DynamicState) error) error {
	if err := f(stateTable{}); err != nil {
		return err
	}
	return errors.New("commit failed")
}

func TestWebhookOnlySendsToConfiguredOriginsAfterCommit(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected callback") }))
	defer target.Close()
	t.Setenv("SUPERMOCK_WEBHOOK_ORIGINS", target.URL)
	value := "x"
	hook := models.Webhook{URL: target.URL, Method: "POST"}
	stub := models.RestStub{ID: 1, Name: "save", Method: "GET", Path: "/save", Type: "text", RequestConditions: &models.RequestConditions{Webhooks: []models.Webhook{hook},
		StateOperations: []models.StateOperation{{Operation: "SET", Key: "x", Value: &value}}}}
	store := &failedCommitStore{&stateTestStore{testStore: &testStore{stubs: []models.RestStub{stub}}}}
	s := New(nil, store, store, store, store)
	w := httptest.NewRecorder()
	s.ServeStub(w, httptest.NewRequest("GET", "/projects/1/save", nil))
	if w.Code != 500 || len(s.webhooks.slots) != 0 {
		t.Fatal(w.Code)
	}
	for _, raw := range []string{"https://example.invalid/path", "file:///test", "https://user@example.invalid"} {
		hook.URL = raw
		if _, err := s.webhooks.prepare(hook, &templateRenderer{}); err == nil {
			t.Fatal("unexpected destination accepted")
		}
	}
	hook.URL = target.URL
	hook.Headers = map[string]string{"Host": "other.invalid"}
	if err := validateWebhooks([]models.Webhook{hook}, nil); err == nil {
		t.Fatal("reserved header accepted")
	}
}
