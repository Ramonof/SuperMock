package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestExpressionDiagnosticsInRequestLog(t *testing.T) {
	for _, tc := range []struct {
		name, expr                   string
		capture, fallback, hasOutput bool
		status                       int
	}{
		{"off", "value={{request.query.q.[0]}}", false, false, false, 404},
		{"unmatched", "value={{request.query.q.[0]}}", true, false, true, 404},
		{"fallback", "value={{request.query.q.[0]}}", true, true, true, 200},
		{"true", "true", true, false, false, 200},
		{"false", "false", true, false, false, 404},
		{"render error", "{{parseDate 'bad' format='yyyy'}}", true, false, false, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := models.RestStub{ID: 17, Path: "/debug", Method: "GET", Type: "text", RequestConditions: &models.RequestConditions{Expression: &tc.expr}}
			store := &recordingJournalStore{testStore: &testStore{stubs: []models.RestStub{stub}}, settings: models.JournalSettings{RecordExpressionOutput: tc.capture}}
			if tc.fallback {
				store.stubs = append(store.stubs, models.RestStub{ID: 18, Path: "/debug", Method: "GET", Type: "text", ResponseBody: "fallback"})
			}
			service := New(nil, store, store, store, store)
			w := httptest.NewRecorder()
			service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/debug?q=example", nil))
			if w.Code != tc.status || len(store.logs) != 1 || tc.fallback && w.Body.String() != "fallback" {
				t.Fatalf("response %d %s, logs %v", w.Code, w.Body, store.logs)
			}
			fields := store.logs[0].RequestFields
			if !tc.hasOutput {
				if fields != nil {
					t.Fatalf("unexpected capture: %+v", fields)
				}
				return
			}
			if fields == nil || fields.ExpressionDiagnostics == nil {
				t.Fatal("diagnostics missing")
			}
			trace := fields.ExpressionDiagnostics
			want := models.ExpressionOutput{StubID: 17, Text: "value=example"}
			if len(trace.Outputs) != 1 || trace.Outputs[0] != want || trace.Omitted != 0 {
				t.Fatal(trace)
			}
		})
	}
}

func TestExpressionDiagnosticsBoundaries(t *testing.T) {
	store := &recordingJournalStore{testStore: &testStore{}, settings: models.JournalSettings{RecordExpressionOutput: true, HeaderNames: []string{"X-Test"}}}
	service := New(nil, store, store, store, store)
	r := httptest.NewRequest("GET", "/projects/1/debug", nil)
	r.Header.Set("X-Test", "kept")
	r = service.captureJournalData(r, 1, requestTarget{})
	values := []string{"", strings.Repeat("a", 4093) + "猫", strings.Repeat("b", 4094) + "猫", "before\x00after\xff"}
	for i := 0; i < 19; i++ {
		recordExpressionOutput(r, i+1, values[i%len(values)])
	}
	logger, _ := service.journalLogger(r)
	if err := logger.RecordRestRequest(r.Context(), models.RestRequestLog{}); err != nil {
		t.Fatal(err)
	}
	fields := store.logs[0].RequestFields
	trace := fields.ExpressionDiagnostics
	if len(trace.Outputs) != 16 || trace.Omitted != 3 || fields.Headers["X-Test"][0] != "kept" {
		t.Fatal(trace, fields.Headers)
	}
	if trace.Outputs[0].Text != "" || trace.Outputs[1].Text != values[1] || trace.Outputs[1].Truncated ||
		trace.Outputs[2].Text != strings.Repeat("b", 4094) || !trace.Outputs[2].Truncated || trace.Outputs[3].Text != "before�after�" || trace.Outputs[15].StubID != 16 {
		t.Fatal("incorrect captured text", trace.Outputs)
	}
}
