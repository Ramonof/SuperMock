package rest

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type recordingJournalStore struct {
	*testStore
	enabled bool
}

func (s *recordingJournalStore) JournalBodyCapture(context.Context, int) (bool, error) {
	return s.enabled, nil
}
func (s *recordingJournalStore) SetJournalBodyCapture(_ context.Context, _ int, enabled bool) error {
	s.enabled = enabled
	return nil
}

func TestProjectJournalCapture(t *testing.T) {
	store := &recordingJournalStore{testStore: &testStore{stubs: []models.RestStub{{ID: 1, Method: "POST", Path: "/echo", Type: "template", ResponseBody: "{{{request.body}}}"}}}}
	s := New(nil, store, store, store, store)
	settings := func(method, body string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		r := mux.SetURLVars(httptest.NewRequest(method, "/", strings.NewReader(body)), map[string]string{"project_id": "1"})
		s.ManageJournalCapture(w, r)
		if w.Code != status {
			t.Fatal(w.Code, w.Body.String())
		}
		return strings.TrimSpace(w.Body.String())
	}
	if settings("GET", "", 200) != `{"recordBodies":false}` {
		t.Fatal("unexpected initial settings")
	}
	for _, body := range []string{`{}`, `{"recordBodies":null}`, `{"recordBodies":"true"}`, `{"recordBodies":true,"typo":1}`, `{"recordBodies":true}{}`} {
		settings("PUT", body, 400)
		if store.enabled {
			t.Fatal(body)
		}
	}
	for _, enabled := range []bool{false, true, false} {
		if enabled {
			settings("PUT", `{"recordBodies":true}`, 200)
		} else {
			settings("PUT", `{"recordBodies":false}`, 200)
		}
		for _, path := range []string{"/echo", "/missing"} {
			w := httptest.NewRecorder()
			s.ServeStub(w, httptest.NewRequest("POST", "/projects/1"+path, strings.NewReader("Привет <world>")))
			if (path == "/echo" && (w.Code != 200 || w.Body.String() != "Привет <world>")) || (path == "/missing" && w.Code != 404) {
				t.Fatal(path, w.Code, w.Body)
			}
			value := store.logs[len(store.logs)-1].RequestBody
			if (value != nil) != enabled || value != nil && *value != "Привет <world>" {
				t.Fatal(path, value)
			}
		}
	}
}

func TestCapturePreservesStream(t *testing.T) {
	store := &recordingJournalStore{testStore: &testStore{}, enabled: true}
	s := New(nil, store, store, store, store)
	for _, body := range []string{"", strings.Repeat("x", maxJournalBody), strings.Repeat("y", maxJournalBody+10), "A\x00B", "\xff"} {
		for _, chunked := range []bool{false, true} {
			r := httptest.NewRequest("POST", "/", strings.NewReader(body))
			if chunked {
				r.ContentLength = -1
			}
			r = s.captureJournalBody(r, 1)
			data, err := io.ReadAll(r.Body)
			if err != nil || string(data) != body {
				t.Fatal("stream changed", len(body), chunked, err)
			}
			captured, ok := r.Context().Value(capturedBodyKey{}).(string)
			if ok != (len(body) == maxJournalBody) || ok && captured != body {
				t.Fatal("capture", len(body), chunked)
			}
		}
	}
	wantErr := errors.New("broken stream")
	r := httptest.NewRequest("POST", "/", io.MultiReader(strings.NewReader("prefix"), &replayError{wantErr}))
	r = s.captureJournalBody(r, 1)
	data, err := io.ReadAll(r.Body)
	if string(data) != "prefix" || !errors.Is(err, wantErr) || r.Context().Value(capturedBodyKey{}) != nil {
		t.Fatal(string(data), err)
	}
}
