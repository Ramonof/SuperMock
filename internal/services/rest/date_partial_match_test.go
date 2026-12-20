package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestPartialDatesInExportedMapping(t *testing.T) {
	const src = `{"request":{"method":"POST","urlPath":"/plan","queryParameters":{"year":{"equalToDateTime":"2024"}},"headers":{"X-Start":{"after":"2024-01","actualFormat":"MM/yyyy"}},"bodyPatterns":[{"matchesJsonPath":{"expression":"$.end","before":"2025"}}]},"response":{"status":201}}`
	var m wireMapping
	if err := json.Unmarshal([]byte(src), &m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	out, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"mappings": []wireMapping{out}})
	if err != nil {
		t.Fatal(err)
	}
	playback, err := NewPlayback(data)
	if err != nil {
		t.Fatal(err)
	}
	svc := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for _, tc := range []struct {
		year, start, end string
		code             int
	}{
		{"2024", "02/2024", "2024-12", 201},
		{"2024-01-01", "02/2024", "2024-12", 201},
		{"2024-01-02", "02/2024", "2024-12", 404},
		{"2024", "01/2024", "2024-12", 404},
		{"2024", "02/2024", "2025", 404},
		{"2024", "02/2024", "2024-13", 404},
	} {
		for _, path := range []string{"/plan", "/projects/1/plan"} {
			req := httptest.NewRequest("POST", path+"?year="+tc.year, strings.NewReader(`{"end":"`+tc.end+`"}`))
			req.Header.Set("X-Start", tc.start)
			w := httptest.NewRecorder()
			if path == "/plan" {
				playback.ServeHTTP(w, req)
			} else {
				svc.ServeStub(w, req)
			}
			if w.Code != tc.code {
				t.Errorf("%s %+v got %d", path, tc, w.Code)
			}
		}
	}
}
