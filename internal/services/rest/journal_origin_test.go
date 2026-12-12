package rest

import (
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestJournalOriginIndependentOfRecordedURL(t *testing.T) {
	store := &recordingJournalStore{testStore: &testStore{}, settings: models.JournalSettings{RecordOrigin: true}}
	s := New(nil, store, store, store, store)
	for _, tc := range []struct {
		target, scheme, host string
		port                 int
	}{
		{"http://MOCK.example/projects/1/a?hidden=yes", "http", "mock.example", 80},
		{"https://mock.example/projects/1/a", "https", "mock.example", 443},
		{"https://[2001:0db8::1]:8443/projects/1/a", "https", "2001:db8::1", 8443},
	} {
		r := httptest.NewRequest("GET", tc.target, nil)
		r.Header.Set("X-Forwarded-Proto", "other")
		r.Header.Set("X-Forwarded-Host", "ignored")
		s.ServeStub(httptest.NewRecorder(), r)
		f := store.logs[len(store.logs)-1].RequestFields
		if f == nil || f.Scheme != tc.scheme || f.Host != tc.host || f.Port != tc.port || f.URL != "" {
			t.Fatal(tc, f)
		}
	}
	for _, mode := range []bool{false, true} {
		o, err := parseJournalQuery("scheme=https&port=8443&host=%5B2001:0DB8::1%5D", mode)
		if err != nil || o.filter.Host != "2001:db8::1" || o.filter.Port != 8443 || o.filter.Scheme != "https" {
			t.Fatal(o, err)
		}
		for _, raw := range []string{"scheme=ftp", "host=example.org:8888", "host=evil%2Fpath", "port=0", "port=65536", "port=-1", "port=no"} {
			if _, err := parseJournalQuery(raw, mode); err == nil {
				t.Fatal(raw)
			}
		}
	}
}
