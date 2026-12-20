package postgresql

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/rest"
	"github.com/gorilla/mux"
)

func TestJournalMetadataAtRequestTime(t *testing.T) {
	s := auditTestStorage(t, 116)
	ctx := audit.WithActor(context.Background(), "owner")
	enabled := true
	_, err := s.UpdateJournalSettings(ctx, 1, models.JournalSettingsUpdate{RecordBodies: &enabled, IncludeBinaryBodies: &enabled, RecordOrigin: &enabled, RecordURL: &enabled, HeaderNames: []string{"X-Trace"}})
	if err != nil {
		t.Fatal(err)
	}
	stub, err := s.SaveStub(ctx, models.RestStub{ProjectId: 1, Name: "hook", Method: "POST", Path: "/hook", Type: "text", ResponseBody: "ok", ResponseStatus: 200, QueryParams: "{}", ResponseHeaders: "{}", ResponseSequence: "[]",
		RequestConditions: &models.RequestConditions{Metadata: models.StubMetadata{"suite": json.RawMessage(`"one"`)}}})
	if err != nil {
		t.Fatal(err)
	}
	api := rest.New(nil, s, s, s, s)
	send := func(body string) {
		t.Helper()
		r := httptest.NewRequest("POST", "https://mock.test/projects/1/hook?value=a%2Fb", strings.NewReader(body))
		r.Header.Set("X-Trace", "stored")
		r.Header.Set("X-Secret", "never-captured")
		w := httptest.NewRecorder()
		api.ServeStub(w, r)
		if w.Code != 200 || w.Body.String() != "ok" {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	send("payload")
	send("\x00\xff")
	stub.RequestConditions.Metadata["suite"] = json.RawMessage(`"two"`)
	if _, err := s.UpdateStub(ctx, stub); err != nil {
		t.Fatal(err)
	}
	send("later")
	if _, err := s.db.Exec(`INSERT INTO projects(name) VALUES ('second');
        INSERT INTO rest_request_logs(project_id,method,path,status,matched,request_fields,grpc_code)
        VALUES (1,'GET','/other',404,false,'{"stubMetadata":{"suite":"one"}}',NULL),
               (1,'POST','/grpc',200,true,'{"stubMetadata":{"suite":"one"}}',0),
               (1,'POST','/legacy',200,true,NULL,NULL),
               (2,'POST','/other',200,true,'{"stubMetadata":{"suite":"one"}}',NULL)`); err != nil {
		t.Fatal(err)
	}
	const query = `{"matchesJsonPath":{"expression":"$.suite","equalTo":"one"}}`
	var pattern models.BodyMatcher
	if err = json.Unmarshal([]byte(query), &pattern); err != nil {
		t.Fatal(err)
	}
	fail := errors.New("result writer failed")
	visited := 0
	err = s.RemoveRequestsByMetadata(ctx, 1, pattern, func(entry models.RestRequestLog, at time.Time) error {
		visited++
		if visited == 2 {
			return fail
		}
		return nil
	})
	if !errors.Is(err, fail) || visited != 2 {
		t.Fatal(err, visited)
	}
	r := mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(query)), map[string]string{"project_id": "1"})
	w := httptest.NewRecorder()
	api.RemoveRequestsByMetadata(w, r)
	var response struct {
		Requests []struct {
			URL, AbsoluteURL, Method, Body, BodyAsBase64 string
			Headers                                      map[string]string
		}
	}
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Requests) != 2 || strings.Contains(w.Body.String(), "never-captured") {
		t.Fatal(w.Code, w.Body.String())
	}
	first, second := response.Requests[0], response.Requests[1]
	if first.Method != "POST" || first.URL != "/hook?value=a%2Fb" || first.AbsoluteURL != "https://mock.test/hook?value=a%2Fb" || first.Headers["X-Trace"] != "stored" || first.Body != "payload" || second.BodyAsBase64 != "AP8=" {
		t.Fatal(w.Body.String())
	}
	for project, want := range map[string]int{"1": 4, "2": 1} {
		var count int
		if err := s.db.Get(&count, "SELECT count(*) FROM rest_request_logs WHERE project_id=$1", project); err != nil || count != want {
			t.Fatal(project, count, err)
		}
	}
}
