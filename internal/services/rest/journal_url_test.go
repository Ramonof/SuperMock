package rest

import (
	"net/http/httptest"
	"net/url"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestJournalURLCaptureAndFilters(t *testing.T) {
	store := &recordingJournalStore{testStore: &testStore{}, settings: models.JournalSettings{RecordURL: true}}
	s := New(nil, store, store, store, store)
	for _, target := range []string{"/one%2Ftwo?x=1&x=2", "/one%2ftwo?x=2&x=1", "/one/two?", "/one/two", "/"} {
		w := httptest.NewRecorder()
		s.ServeStub(w, httptest.NewRequest("GET", "/projects/001"+target, nil))
		fields := store.logs[len(store.logs)-1].RequestFields
		if fields == nil || fields.URL != target {
			t.Fatal(target, fields)
		}
	}
	for _, tc := range []struct {
		key, value string
		want       []bool
	}{
		{"url", "/one%2Ftwo?x=1&x=2", []bool{true, false, false, false, false}},
		{"url", "/one/two?", []bool{false, false, true, false, false}},
		{"urlPattern", `/one%2[Ff]two\?x=\d&x=\d`, []bool{true, true, false, false, false}},
		{"urlPath", "/one/two", []bool{false, false, true, true, false}},
		{"urlPathPattern", "/one.*", []bool{true, true, true, true, false}},
	} {
		options, err := parseJournalQuery(tc.key+"="+url.QueryEscape(tc.value), false)
		if err != nil {
			t.Fatal(tc, err)
		}
		for i, entry := range store.logs {
			if entry.RequestFields.Matches(options.filter.Rules) != tc.want[i] {
				t.Fatal(tc, i)
			}
		}
		if (&models.JournalFields{}).Matches(options.filter.Rules) {
			t.Fatal("unrecorded URL matched", tc)
		}
	}
	for _, raw := range []string{"url=relative", "urlPattern=%28", "url=/a&urlPath=/a", "urlPath=/x%3Fa=1", "urlPathPattern=/a&urlPattern=/b"} {
		if _, err := parseJournalQuery(raw, true); err == nil {
			t.Fatal(raw)
		}
	}
}
