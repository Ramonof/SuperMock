package rest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestBinaryJournalCaptureKeepsOriginalStream(t *testing.T) {
	store := &recordingJournalStore{testStore: &testStore{}}
	service := New(nil, store, store, store, store)
	for _, tc := range []struct {
		record, includeBinary bool
		size                  int
		want                  bool
	}{
		{false, true, 2, false}, {true, false, 2, false},
		{true, true, 2, true}, {true, true, maxJournalBody, true},
		{true, true, maxJournalBody + 1, false},
	} {
		store.settings = models.JournalSettings{RecordBodies: tc.record, IncludeBinaryBodies: tc.includeBinary}
		data := bytes.Repeat([]byte{0xff}, tc.size)
		data[0] = 0
		for _, chunked := range []bool{false, true} {
			req := httptest.NewRequest("POST", "/", bytes.NewReader(data))
			if chunked {
				req.ContentLength = -1
			}
			req = service.captureJournalData(req, 1, requestTarget{full: "/"})
			capture, ok := req.Context().Value(journalCaptureKey{}).(journalCapture)
			if ok != tc.want || ok && (capture.body != nil || capture.binaryBody == nil || !bytes.Equal(*capture.binaryBody, data)) {
				t.Fatal(tc, chunked)
			}
			actual, err := io.ReadAll(req.Body)
			if err != nil || !bytes.Equal(actual, data) {
				t.Fatal("request stream changed", tc, chunked, err)
			}
		}
	}
}

type recordingJournalStore struct {
	*testStore
	settings models.JournalSettings
}

func (s *recordingJournalStore) JournalSettings(context.Context, int) (models.JournalSettings, error) {
	return s.settings, nil
}
func (s *recordingJournalStore) UpdateJournalSettings(_ context.Context, _ int, u models.JournalSettingsUpdate) (models.JournalSettings, error) {
	if u.IncludeBinaryBodies != nil {
		s.settings.IncludeBinaryBodies = *u.IncludeBinaryBodies
	}
	if u.RecordOrigin != nil {
		s.settings.RecordOrigin = *u.RecordOrigin
	}
	if u.RecordURL != nil {
		s.settings.RecordURL = *u.RecordURL
	}
	if u.RecordBodies != nil {
		s.settings.RecordBodies = *u.RecordBodies
	}
	if u.CookieNames != nil {
		s.settings.CookieNames = u.CookieNames
	}
	if u.HeaderNames != nil {
		s.settings.HeaderNames = u.HeaderNames
	}
	if u.QueryNames != nil {
		s.settings.QueryNames = u.QueryNames
	}
	return s.settings, nil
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
		if store.settings.RecordBodies {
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
	store := &recordingJournalStore{testStore: &testStore{}, settings: models.JournalSettings{RecordBodies: true}}
	s := New(nil, store, store, store, store)
	for _, body := range []string{"", strings.Repeat("x", maxJournalBody), strings.Repeat("y", maxJournalBody+10), "A\x00B", "\xff"} {
		for _, chunked := range []bool{false, true} {
			r := httptest.NewRequest("POST", "/", strings.NewReader(body))
			if chunked {
				r.ContentLength = -1
			}
			r = s.captureJournalData(r, 1, requestTarget{full: "/"})
			data, err := io.ReadAll(r.Body)
			if err != nil || string(data) != body {
				t.Fatal("stream changed", len(body), chunked, err)
			}
			captured, ok := r.Context().Value(journalCaptureKey{}).(journalCapture)
			if ok != (len(body) == maxJournalBody) || ok && (captured.body == nil || *captured.body != body) {
				t.Fatal("capture", len(body), chunked)
			}
		}
	}
	wantErr := errors.New("broken stream")
	r := httptest.NewRequest("POST", "/", io.MultiReader(strings.NewReader("prefix"), &replayError{wantErr}))
	r = s.captureJournalData(r, 1, requestTarget{full: "/"})
	data, err := io.ReadAll(r.Body)
	if string(data) != "prefix" || !errors.Is(err, wantErr) || r.Context().Value(journalCaptureKey{}) != nil {
		t.Fatal(string(data), err)
	}
}
