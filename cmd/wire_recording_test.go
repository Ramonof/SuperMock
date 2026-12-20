package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"

	"strconv"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage/postgresql"
	"github.com/gorilla/mux"
)

func checkRecordingStatus(t *testing.T, store *postgresql.Storage, call mappingCall, owner, reader string, project int) {
	t.Helper()
	ctx := context.Background()
	path := "/api/v1/mock-apis/" + strconv.Itoa(project) + "/recordings/status"
	call("GET", path, "", "", 401)
	call("GET", path+"?target=true", reader, "", 400)
	call("GET", "/api/v1/mock-apis/2147483647/recordings/status", owner, "", 404)
	call("GET", "/api/v1/mock-apis/2147483647/recordings/status", reader, "", 403)
	check := func(want string) {
		t.Helper()
		for _, token := range []string{owner, reader} {
			if got := call("GET", path, token, "", 200); strings.TrimSpace(got) != `{"status":"`+want+`"}` {
				t.Fatal(got)
			}
		}
	}
	check("NeverStarted")
	first, err := store.StartProxyRecording(ctx, project, "https://private.invalid/secret", "", "")
	if err != nil {
		t.Fatal(err)
	}
	check("Recording")
	if err = store.StopProxyRecording(ctx, project, first.ID); err != nil {
		t.Fatal(err)
	}
	check("Stopped")
	second, err := store.StartProxyRecording(ctx, project, "https://other.invalid", "", "")
	if err != nil {
		t.Fatal(err)
	}
	check("Recording")
	if err = store.StopProxyRecording(ctx, project, second.ID); err != nil {
		t.Fatal(err)
	}
	check("Stopped")
}

func checkWireRecording(t *testing.T, store *postgresql.Storage, owner, peer string, manager, member int) {
	t.Helper()
	ctx := context.Background()
	p, err := store.CreateMockAPI(ctx, models.MockAPI{Name: "Recording test", Hostname: "recording"}, manager)
	if err != nil {
		t.Fatal(err)
	}
	grant := func(role string) {
		if err := store.SetProjectRole(ctx, p.ID, "user", member, role); err != nil {
			t.Fatal(err)
		}
	}
	grant("read")
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/stock" || r.URL.RawQuery != "a=1" || r.Header.Get("Authorization") != "" {
			t.Error(r.URL)
		}
		w.Header().Set("Set-Cookie", "private=do-not-record")
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("X-Private", "secret-header")
		w.WriteHeader(202)
		_, _ = w.Write([]byte("reply-" + strconv.Itoa(int(calls.Add(1)))))
	}))
	defer upstream.Close()
	t.Setenv("SUPERMOCK_RECORDING_ORIGINS", upstream.URL)
	call := workspaceTestCall(t, newWorkspaceHTTP(mux.NewRouter(), store, 0))
	path := "/api/v1/mock-apis/" + strconv.Itoa(p.ID)
	var info struct {
		MockAPI struct {
			Links struct{ Recordings map[string]string }
		}
	}
	if err = json.Unmarshal([]byte(call("GET", path, owner, "", 200)), &info); err != nil {
		t.Fatal(err)
	}
	links := info.MockAPI.Links.Recordings
	for _, key := range []string{"start", "status", "stop", "snapshot"} {
		if links[key] != path+"/recordings/"+key {
			t.Fatal(links)
		}
	}
	start, stop := links["start"], links["stop"]
	body := `{"targetBaseUrl":"` + upstream.URL + `/v1"`
	call("POST", start, peer, body+"}", 403)
	call("POST", stop, peer, "", 403)
	call("POST", links["snapshot"], peer, "{}", 403)
	grant("write")
	call("POST", start, peer, `{"targetBaseUrl":"https://denied.invalid"}`, 403)
	for _, invalid := range []string{"{}", body + `,"persist":null}`, body + `,"typo":true}`, body + `,"persist":true,"persist":false}`, body + "}{}"} {
		call("POST", start, owner, invalid, 400)
	}
	call("POST", stop, owner, "", 409)
	call("POST", start, peer, body+`,"persist":false,"repeatsAsScenarios":false}`, 200)
	call("POST", start, owner, body+"}", 409)
	call("POST", stop, owner, "{}", 400)
	native := "/api/v1/projects/" + strconv.Itoa(p.ID) + "/recording"
	var active struct {
		ID       string
		Deferred struct{ Persist, RepeatsAsScenarios bool }
	}
	raw := call("GET", native, peer, "", 200)
	if json.Unmarshal([]byte(raw), &active) != nil || active.ID == "" || !strings.Contains(raw, `"deferred"`) || active.Deferred.Persist || active.Deferred.RepeatsAsScenarios {
		t.Fatal(raw)
	}
	call("DELETE", native+"?id="+active.ID, peer, "", 409)
	call("POST", stop+"?sessionId=2147483647", peer, "", 409)
	call("POST", stop+"?sessionId=0", peer, "", 400)
	call("POST", stop+"?sessionId=1&sessionId=2", peer, "", 400)
	const target = "http://recording.mock.localhost/stock?a=1"
	hit := func(want string) {
		t.Helper()
		if got := call("GET", target, owner, "", 202); got != want {
			t.Fatal(got, want)
		}
	}
	hit("reply-1")
	hit("reply-2")
	snap := links["snapshot"]
	t.Run("RecordingSnapshot", func(t *testing.T) {
		for _, invalid := range []string{`{"filters":{"ids":["bad"]}}`, `{"filters":{"method":"GET","method":"PUT"}}`, `{"filters":{"typo":"x"}}`, `{"outputFormat":"none"}`, `{"targetBaseUrl":"http://example.org"}`} {
			call("POST", snap, owner, invalid, 400)
		}
		var journal struct{ Requests []struct{ ID string } }
		raw := call("GET", path+"/requests", peer, "", 200)
		if err := json.Unmarshal([]byte(raw), &journal); err != nil || len(journal.Requests) != 2 {
			t.Fatal(raw, err)
		}
		newest := journal.Requests[0].ID
		for _, bad := range []string{`""`, `"0"`, `"-1"`, `"01"`, `"9223372036854775808"`, `12`, `null`} {
			call("POST", snap, peer, `{"persist":false,"filters":{"sessionId":`+bad+"}}", 400)
		}
		only := `{"persist":false,"filters":{"sessionId":"` + active.ID + `"}}`
		first := call("POST", snap, peer, only, 200)
		if !strings.Contains(first, "reply-1") || strings.Contains(first, "reply-2") || strings.Contains(first, "scenarioName") {
			t.Fatal(first)
		}
		both := call("POST", snap, peer, `{"persist":false,"repeatsAsScenarios":true,"filters":{"sessionId":"`+active.ID+`"}}`, 200)
		if !strings.Contains(both, "reply-1") || !strings.Contains(both, "reply-2") || !strings.Contains(both, "scenarioName") {
			t.Fatal(both)
		}
		newestOnly := call("POST", snap, peer, `{"persist":false,"filters":{"sessionId":"`+active.ID+`","ids":["`+newest+`"]}}`, 200)
		if !strings.Contains(newestOnly, "reply-2") || strings.Contains(newestOnly, "reply-1") {
			t.Fatal(newestOnly)
		}
		pick := `{"persist":false,"filters":{"ids":["` + newest + `"],"method":"GET","urlPathPattern":"/sto.*"}}`
		got := call("POST", snap, peer, pick, 200)
		if !strings.Contains(got, "reply-2") || strings.Contains(got, "reply-1") || !strings.Contains(got, `"url":"/stock?a=1"`) {
			t.Fatal(got)
		}
		if got := call("POST", snap, peer, `{"persist":false,"filters":{"method":"POST"}}`, 200); strings.TrimSpace(got) != `{"mappings":[]}` {
			t.Fatal(got)
		}
		if got := call("POST", snap, peer, `{"outputFormat":"IDS","filters":{"ids":[]}}`, 200); strings.TrimSpace(got) != `{"ids":[]}` {
			t.Fatal(got)
		}
		if got := call("POST", snap, peer, `{"persist":false}`, 200); !strings.Contains(got, "reply-1") || !strings.Contains(got, "reply-2") || !strings.Contains(got, "scenarioName") {
			t.Fatal(got)
		}
		if got := call("GET", links["status"], peer, "", 200); !strings.Contains(got, "Recording") {
			t.Fatal(got)
		}
		call("DELETE", path+"/requests/"+newest, peer, "", 200)
		if got := call("POST", snap, peer, pick, 200); strings.TrimSpace(got) != `{"mappings":[]}` {
			t.Fatal(got)
		}
	})
	if got := call("GET", path+"/mappings", owner, "", 200); !strings.Contains(got, `"total":0`) {
		t.Fatal(got)
	}
	preview := call("POST", stop+"?sessionId="+active.ID, peer, "", 200)
	if !strings.Contains(preview, `"persistent":false`) || !strings.Contains(preview, "reply-1") || strings.Contains(preview, "reply-2") || strings.Contains(preview, "do-not-record") {
		t.Fatal(preview)
	}
	call("GET", target, "", "", 404)
	call("POST", start, owner, body+"}", 200)
	hit("reply-3")
	hit("reply-4")
	call("POST", snap, owner, `{"persist":false,"filters":{"sessionId":"`+active.ID+`"}}`, 409)
	// A new router must see staged captures and the active session.
	call = workspaceTestCall(t, newWorkspaceHTTP(mux.NewRouter(), store, 0))
	result := call("POST", stop, peer, "", 200)
	var out struct {
		Mappings []struct {
			ID, UUID, ScenarioName string
			Persistent             bool
		}
	}
	if err = json.Unmarshal([]byte(result), &out); err != nil || len(out.Mappings) != 2 || out.Mappings[0].ScenarioName == "" || out.Mappings[0].ScenarioName != out.Mappings[1].ScenarioName {
		t.Fatal(result, err)
	}
	for _, m := range out.Mappings {
		if !m.Persistent || m.ID == "" || m.UUID != m.ID {
			t.Fatal(m)
		}
		call("GET", path+"/mappings/"+m.ID, peer, "", 200)
	}
	hit("reply-3")
	hit("reply-4")
	if calls.Load() != 4 {
		t.Fatal(calls.Load())
	}
	t.Run("SavedSnapshot", func(t *testing.T) {
		call("POST", start, peer, body+`,"persist":false}`, 200)
		reply := call("POST", target, "", "", 202)
		raw := call("POST", snap, peer, `{"outputFormat":"IDS","filters":{"method":"POST"}}`, 200)
		var result struct{ IDs []string }
		if err := json.Unmarshal([]byte(raw), &result); err != nil || len(result.IDs) != 1 {
			t.Fatal(raw, err)
		}
		if got := call("GET", path+"/mappings/"+result.IDs[0], peer, "", 200); !strings.Contains(got, reply) {
			t.Fatal(got)
		}
		if got := call("POST", stop, peer, "", 200); !strings.Contains(got, reply) {
			t.Fatal(got)
		}
		if got := call("POST", snap, peer, "{}", 200); strings.TrimSpace(got) != `{"mappings":[]}` {
			t.Fatal(got)
		}
		call("DELETE", path+"/mappings/"+result.IDs[0], peer, "", 200)
		call("GET", "http://recording.mock.localhost/ordinary", "", "", 404)
		got := call("POST", snap, peer, `{"persist":false,"filters":{"allowNonProxied":true,"urlPath":"/ordinary"}}`, 200)
		if !strings.Contains(got, `"status":404`) || !strings.Contains(got, "/ordinary") {
			t.Fatal(got)
		}
	})
	t.Run("RecordingIDs", func(t *testing.T) {
		call("POST", start, peer, body+`,"outputFormat":"UNKNOWN"}`, 400)
		call("POST", start, peer, body+`,"outputFormat":"IDS"}`, 200)
		got := call("PATCH", target, "", "", 202)
		var out struct {
			IDs []string `json:"ids"`
		}
		raw := call("POST", stop, peer, "", 200)
		if err := json.Unmarshal([]byte(raw), &out); err != nil || len(out.IDs) != 1 || strings.Contains(raw, "mappings") || strings.Contains(raw, got) {
			t.Fatal(raw, err)
		}
		if saved := call("GET", path+"/mappings/"+out.IDs[0], peer, "", 200); !strings.Contains(saved, got) {
			t.Fatal(saved)
		}
		call("POST", start, peer, body+`,"outputFormat":"IDS"}`, 200)
		if raw := call("POST", stop, peer, "", 200); strings.TrimSpace(raw) != `{"ids":[]}` {
			t.Fatal(raw)
		}
	})
	t.Run("BodyPattern", func(t *testing.T) {
		call("POST", start, peer, body+`,"requestBodyPattern":{"matcher":"equalToXml","ignoreExtraElements":true}}`, 400)
		call("POST", start, peer, body+`,"requestBodyPattern":{"matcher":"equalToJson","ignoreArrayOrder":false,"ignoreExtraElements":true}}`, 200)
		settings := "/api/v1/projects/" + strconv.Itoa(p.ID) + "/journal-settings"
		call("PUT", settings, owner, `{"recordBodies":true}`, 200)
		reply := call("PUT", target, "", `{"lines":[1,2]}`, 202)
		inherited := call("POST", snap, peer, `{"persist":false,"filters":{"bodyPatterns":[{"contains":"lines"}]}}`, 200)
		if !strings.Contains(inherited, `"equalToJson"`) || !strings.Contains(inherited, `"ignoreExtraElements":true`) || strings.Contains(inherited, `"ignoreArrayOrder":true`) {
			t.Fatal(inherited)
		}
		changed := call("POST", snap, peer, `{"persist":false,"requestBodyPattern":{"matcher":"equalTo","caseInsensitive":true}}`, 200)
		if strings.Contains(changed, `"equalToJson"`) || !strings.Contains(changed, `"caseInsensitive":true`) {
			t.Fatal(changed)
		}
		call("PUT", settings, owner, `{"recordBodies":false}`, 200)
		raw := call("POST", stop, peer, "", 200)
		if !strings.Contains(raw, `"ignoreExtraElements":true`) || !strings.Contains(raw, `"equalToJson"`) {
			t.Fatal(raw)
		}
		if got := call("PUT", target, "", `{"extra":1,"lines":[1,2]}`, 202); got != reply {
			t.Fatal(got)
		}
		call("PUT", target, "", `{"lines":[2,1]}`, 404)
	})
	t.Run("Filters", func(t *testing.T) {
		for _, bad := range []string{`"filters":{"urlPattern":"("}`, `"filters":{"customMatcher":{"name":"x"}}`, `"captureHeaders":{"Authorization":{}}`, `"captureHeaders":{"X-A":{},"x-a":{}}`, `"captureHeaders":{"X-A":{"typo":true}}`} {
			call("POST", start, peer, body+","+bad+"}", 400)
		}
		call("POST", start, peer, body+`,"filters":{"method":"POST","urlPathPattern":"/sto.*","headers":{"X-Plan":{"equalTo":"Gold"}}},"captureHeaders":{"X-Plan":{"caseInsensitive":true}}}`, 200)
		router := newWorkspaceHTTP(mux.NewRouter(), store, 0)
		send := func(plan string, want int, disposition string) string {
			t.Helper()
			req := httptest.NewRequest("POST", target, nil)
			req.Header.Set("X-Plan", plan)
			req.Header.Set("X-Private", "not-a-matcher")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != want || rec.Header().Get("X-SuperMock-Recording") != disposition {
				t.Fatal(rec.Code, rec.Header(), rec.Body.String())
			}
			return rec.Body.String()
		}
		send("Basic", 202, "discarded")
		gold := send("Gold", 202, "staged")
		got := call("POST", stop, peer, "", 200)
		if !strings.Contains(got, `"caseInsensitive":true`) || strings.Contains(got, "Basic") || strings.Contains(got, "not-a-matcher") || strings.Contains(got, "scenarioName") {
			t.Fatal(got)
		}
		if replay := send("GOLD", 202, ""); replay != gold {
			t.Fatal(replay, gold)
		}
		send("Basic", 404, "")
	})
	t.Run("CaptureAllHeaders", func(t *testing.T) {
		for _, bad := range []string{`"captureAllHeaders":true,"captureHeaders":{}`, `"excludeHeaders":["X-Plan"]`, `"captureAllHeaders":true,"excludeHeaders":["X-Plan","x-plan"]`, `"captureAllHeaders":true,"excludeHeaders":["bad name"]`} {
			call("POST", start, peer, body+","+bad+"}", 400)
			call("POST", snap, peer, "{"+bad+"}", 400)
		}
		call("POST", start, peer, body+`,"persist":false,"captureAllHeaders":true,"excludeHeaders":["X-Private","Host"]}`, 200)
		req := httptest.NewRequest("GET", target, nil)
		req.Header.Set("X-Plan", "premium")
		req.Header.Add("X-Tag", "red")
		req.Header.Add("X-Tag", "green")
		for _, key := range []string{"X-Private", "Authorization", "Cookie", "X-API-Key", "X-Access-Token"} {
			req.Header.Set(key, "hidden-header-value")
		}
		rec := httptest.NewRecorder()
		newWorkspaceHTTP(mux.NewRouter(), store, 0).ServeHTTP(rec, req)
		if rec.Code != 202 || rec.Header().Get("X-SuperMock-Recording") != "staged" {
			t.Fatal(rec.Code, rec.Body.String())
		}
		got := call("POST", snap, peer, `{"persist":false,"captureAllHeaders":true,"excludeHeaders":["x-pLaN"]}`, 200)
		if strings.Contains(got, "premium") || strings.Contains(got, "hidden-header-value") || !strings.Contains(got, "hasExactly") {
			t.Fatal(got)
		}
		selected := call("POST", snap, peer, `{"persist":false,"captureHeaders":{"X-Plan":{}}}`, 200)
		if !strings.Contains(selected, "premium") || strings.Contains(selected, "X-Tag") {
			t.Fatal(selected)
		}
		result := call("POST", stop, peer, "", 200)
		if !strings.Contains(result, "premium") || strings.Contains(result, "hidden-header-value") || !strings.Contains(result, "green") {
			t.Fatal(result)
		}
	})
	t.Run("ExtractBodyCriteria", func(t *testing.T) {
		for _, invalid := range []string{`{"textSizeThreshold":"-1"}`, `{"binarySizeThreshold":"4 PB"}`, `{"binarySizeThreshold":null}`, `{"typo":0}`} {
			call("POST", start, peer, body+`,"extractBodyCriteria":`+invalid+"}", 400)
			call("POST", snap, peer, `{"extractBodyCriteria":`+invalid+"}", 400)
		}
		call("POST", start, peer, body+`,"extractBodyCriteria":{"textSizeThreshold":"2"}}`, 200)
		reply := call("DELETE", target, "", "", 202)
		inline := call("POST", snap, peer, `{"persist":false,"extractBodyCriteria":{"textSizeThreshold":"1 kb"}}`, 200)
		if !strings.Contains(inline, reply) || strings.Contains(inline, "bodyFileName") {
			t.Fatal(inline)
		}
		preview := call("POST", snap, peer, `{"persist":false,"extractBodyCriteria":{"textSizeThreshold":0}}`, 200)
		if !strings.Contains(preview, "supermockBodyFiles") || strings.Contains(preview, reply) {
			t.Fatal(preview)
		}
		result := call("POST", stop, peer, "", 200)
		var batch struct {
			Mappings []struct {
				ID       string
				Response struct{ BodyFileName string }
			}
		}
		if json.Unmarshal([]byte(result), &batch) != nil || len(batch.Mappings) != 1 || strings.Contains(result, reply) || strings.Contains(result, "supermockBodyFiles") {
			t.Fatal(result)
		}
		m := batch.Mappings[0]
		if m.Response.BodyFileName != "recorded-"+m.ID+".txt" {
			t.Fatal(result)
		}
		file := path + "/files/" + m.Response.BodyFileName
		mapping := path + "/mappings/" + m.ID
		call("GET", file, "", "", 401)
		call("GET", strings.TrimSuffix(file, ".txt")+".bin", peer, "", 404)
		grant("read")
		if got := call("GET", file, peer, "", 200); got != reply {
			t.Fatal(got)
		}
		if got := call("HEAD", file, peer, "", 200); got != "" {
			t.Fatal(got)
		}
		grant("write")
		saved := call("GET", mapping, peer, "", 200)
		if !strings.Contains(saved, m.Response.BodyFileName) || strings.Contains(saved, reply) {
			t.Fatal(saved)
		}
		if got := call("PUT", mapping, peer, saved, 200); !strings.Contains(got, m.Response.BodyFileName) {
			t.Fatal(got)
		}
		if got := call("DELETE", target, "", "", 202); got != reply {
			t.Fatal(got)
		}
		call("DELETE", mapping, peer, "", 200)
		call("GET", file, peer, "", 404)
	})
	t.Run("RecordingTransformers", func(t *testing.T) {
		for _, raw := range []string{`"withExtensions":true`, `"transformers":[""]`, `"transformers":[3]`, `"transformerParameters":[]`, `"transformerParameters":{"key":1,"key":2}`} {
			call("POST", start, peer, body+","+raw+"}", 400)
			call("POST", snap, peer, "{"+raw+"}", 400)
		}
		// The Cloud example only changes a header if the extension is installed.
		const options = `"transformers":["modify-response-header"],"transformerParameters":{"headerValue":"123"}`
		call("POST", start, peer, body+`,"persist":false,`+options+"}", 200)
		reply := call("DELETE", target, "", "", 202)
		plain := call("POST", stop, peer, "", 200)
		if !strings.Contains(plain, reply) || strings.Contains(plain, "X-Captured") || strings.Contains(plain, "headerValue") {
			t.Fatal(plain)
		}
		t.Run("JDK", func(t *testing.T) {
			configureRecordingExtensions(t)
			withExtensions := workspaceTestCall(t, newWorkspaceHTTP(mux.NewRouter(), store, 0))
			withExtensions("POST", start, peer, body+","+options+"}", 200)
			expected := withExtensions("DELETE", target, "", "", 202)
			call("POST", stop, peer, "", 503)
			var scopedSession struct{ ID string }
			if err := json.Unmarshal([]byte(call("GET", native, peer, "", 200)), &scopedSession); err != nil {
				t.Fatal(err)
			}
			scoped := `{"persist":false,"filters":{"sessionId":"` + scopedSession.ID + `"}}`
			call("POST", snap, peer, scoped, 503)
			if got := withExtensions("POST", snap, peer, scoped, 200); !strings.Contains(got, `"X-Captured":"123"`) {
				t.Fatal(got)
			}
			failed := withExtensions("POST", snap, peer, "{"+strings.Replace(options, "123", "fail", 1)+"}", 422)
			if strings.Contains(failed, "private failure") {
				t.Fatal(failed)
			}
			preview := withExtensions("POST", snap, peer, `{"persist":false,"transformers":["missing"]}`, 200)
			if !strings.Contains(preview, "recorded /stock?a=1") || strings.Contains(preview, "X-Captured") || !strings.Contains(preview, expected) {
				t.Fatal(preview)
			}
			result := withExtensions("POST", stop, peer, "", 200)
			var batch struct {
				Mappings []struct {
					ID       string
					Response struct{ Headers map[string]any }
				}
			}
			if json.Unmarshal([]byte(result), &batch) != nil || len(batch.Mappings) != 1 || batch.Mappings[0].Response.Headers["X-Captured"] != "123" || !strings.Contains(result, expected) {
				t.Fatal(result)
			}
			mapping := path + "/mappings/" + batch.Mappings[0].ID
			if saved := call("GET", mapping, peer, "", 200); !strings.Contains(saved, `"X-Captured":"123"`) {
				t.Fatal(saved)
			}
			call("DELETE", mapping, peer, "", 200)
			withExtensions("POST", start, peer, body+","+strings.Replace(options, "123", "fail", 1)+"}", 200)
			withExtensions("DELETE", target, "", "", 202)
			withExtensions("POST", stop, peer, "", 422)
			if status := withExtensions("GET", links["status"], peer, "", 200); !strings.Contains(status, `"Recording"`) {
				t.Fatal(status)
			}
			var session struct{ ID string }
			if err := json.Unmarshal([]byte(call("GET", native, peer, "", 200)), &session); err != nil {
				t.Fatal(err)
			}
			call("DELETE", native+"?discard=true&id="+session.ID, peer, "", 200)
			call("DELETE", target, "", "", 404)
		})
	})
	t.Run("JournalResponses", func(t *testing.T) {
		settings := "/api/v1/projects/" + strconv.Itoa(p.ID) + "/journal-settings"
		grant("read")
		call("PUT", settings, peer, `{"recordResponses":true}`, 403)
		grant("write")
		call("PUT", settings, owner, `{"recordResponses":true,"recordUrl":true}`, 200)
		call("POST", start, peer, body+`,"persist":false}`, 200)
		reply := call("DELETE", target, "", "", 202)
		call("POST", stop, peer, "", 200)
		call("PUT", settings, owner, `{"recordResponses":false}`, 200)
		check := func(raw string) {
			t.Helper()
			if !strings.Contains(raw, reply) || !strings.Contains(raw, "text/plain") || strings.Contains(raw, "do-not-record") || strings.Contains(raw, "secret-header") {
				t.Fatal(raw)
			}
		}
		raw := call("GET", path+"/requests?limit=1", peer, "", 200)
		check(raw)
		var journal struct{ Requests []struct{ ID string } }
		if err := json.Unmarshal([]byte(raw), &journal); err != nil || len(journal.Requests) != 1 {
			t.Fatal(raw, err)
		}
		event := path + "/requests/" + journal.Requests[0].ID
		nativeRows := call("GET", "/api/v1/projects/"+strconv.Itoa(p.ID)+"/stub-requests?limit=1", peer, "", 200)
		var summaries []struct {
			ResponseUUID string `json:"response_uuid"`
		}
		if err := json.Unmarshal([]byte(nativeRows), &summaries); err != nil || len(summaries) != 1 || summaries[0].ResponseUUID != journal.Requests[0].ID || strings.Contains(nativeRows, reply) {
			t.Fatal(nativeRows, err)
		}
		check(call("GET", event, peer, "", 200))
		got := call("POST", snap, peer, `{"persist":false}`, 200)
		check(got)
		if !strings.Contains(got, `"url":"/stock?a=1"`) || strings.Count(got, `"response":`) != 1 {
			t.Fatal(got)
		}
		t.Run("SessionExcludesRetainedResponses", func(t *testing.T) {
			call("POST", start, peer, body+`,"persist":false,"outputFormat":"IDS","extractBodyCriteria":{"textSizeThreshold":0}}`, 200)
			var session struct{ ID string }
			if err := json.Unmarshal([]byte(call("GET", native, peer, "", 200)), &session); err != nil {
				t.Fatal(err)
			}
			scoped := `{"persist":false,"filters":{"sessionId":"` + session.ID + `","allowNonProxied":true}}`
			if got := call("POST", snap, peer, scoped, 200); strings.TrimSpace(got) != `{"mappings":[]}` {
				t.Fatal(got)
			}
			activeReply := call("DELETE", target, "", "", 202)
			got := call("POST", snap, peer, scoped, 200)
			if strings.Contains(got, reply) || strings.Count(got, `"response":`) != 1 || !strings.Contains(got, "supermockBodyFiles") {
				t.Fatal(got)
			}
			plain := call("POST", snap, peer, `{"persist":false,"extractBodyCriteria":{},"filters":{"sessionId":"`+session.ID+`"}}`, 200)
			if !strings.Contains(plain, activeReply) || strings.Contains(plain, reply) {
				t.Fatal(plain)
			}
			if finished := call("POST", stop, peer, "", 200); !strings.Contains(finished, `"ids":`) {
				t.Fatal(finished)
			}
			call("POST", snap, peer, scoped, 409)
		})
		call("DELETE", event, peer, "", 200)
		if got := call("POST", snap, peer, `{"persist":false}`, 200); strings.TrimSpace(got) != `{"mappings":[]}` {
			t.Fatal(got)
		}
	})
	t.Run("OrdinaryJournalResponses", func(t *testing.T) {
		settings := "/api/v1/projects/" + strconv.Itoa(p.ID) + "/journal-settings"
		call("PUT", settings, owner, `{"recordResponses":true}`, 200)
		const url = "http://recording.mock.localhost/history"
		raw := call("POST", path+"/mappings", owner, `{"request":{"method":"GET","url":"/history"},"response":{"status":201,"body":"original reply","headers":{"Set-Cookie":"private=value","Content-Language":"fr"}}}`, 201)
		var mapping struct{ ID string }
		if err := json.Unmarshal([]byte(raw), &mapping); err != nil || mapping.ID == "" {
			t.Fatal(raw, err)
		}
		if got := call("GET", url, "", "", 201); got != "original reply" {
			t.Fatal(got)
		}
		call("DELETE", path+"/mappings/"+mapping.ID, owner, "", 200)
		miss := call("GET", url, "", "", 404)
		if got := call("POST", snap, peer, `{"persist":false,"filters":{"urlPath":"/history"}}`, 200); strings.TrimSpace(got) != `{"mappings":[]}` {
			t.Fatal(got)
		}
		got := call("POST", snap, peer, `{"persist":false,"repeatsAsScenarios":true,"filters":{"urlPath":"/history","allowNonProxied":true}}`, 200)
		var out struct {
			Mappings []struct {
				Response struct {
					Status int
					Body   string
				}
			}
		}
		if err := json.Unmarshal([]byte(got), &out); err != nil || len(out.Mappings) != 2 || strings.Contains(got, "private=value") || !strings.Contains(got, "Content-Language") {
			t.Fatal(got, err)
		}
		first, second := out.Mappings[0].Response, out.Mappings[1].Response
		if first.Status != 201 || first.Body != "original reply" || second.Status != 404 || second.Body != miss {
			t.Fatal(got, miss)
		}
		call("POST", start, peer, body+`,"persist":false,"filters":{"method":"PATCH"}}`, 200)
		discarded := call("GET", target, "", "", 202)
		if raw := call("GET", path+"/requests?limit=1", peer, "", 200); strings.Contains(raw, discarded) {
			t.Fatal(raw)
		}
		call("POST", stop, peer, "", 200)
		call("PUT", settings, owner, `{"recordResponses":false}`, 200)
	})
	call("POST", stop, owner, "", 409)
	call("POST", start, owner, body+"}", 200)
	if err := json.Unmarshal([]byte(call("GET", native, owner, "", 200)), &active); err != nil || !active.Deferred.Persist || !active.Deferred.RepeatsAsScenarios {
		t.Fatal(active, err)
	}
	call("DELETE", native+"?id="+active.ID+"&discard=true", owner, "", 200)
	call("POST", stop, owner, "", 409)
	call("DELETE", path, owner, "", 204)
}

func configureRecordingExtensions(t *testing.T) {
	t.Helper()
	core := os.Getenv("SUPERMOCK_TEST_WIREMOCK_JAR")
	if core == "" {
		t.Skip("set SUPERMOCK_TEST_WIREMOCK_JAR and JAVA_HOME to exercise recording extensions")
	}
	dir := t.TempDir()
	classes, plugins := filepath.Join(dir, "classes"), filepath.Join(dir, "plugins")
	spi := filepath.Join(classes, "META-INF", "services")
	for _, folder := range []string{spi, plugins} {
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for iface, provider := range map[string]string{"Extension": "fixture.RecordingFixture", "ExtensionFactory": "fixture.RecordingFixture$Factory"} {
		if err := os.WriteFile(filepath.Join(spi, "com.github.tomakehurst.wiremock.extension."+iface), []byte(provider+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	build := func(tool string, args ...string) {
		out, err := exec.Command(filepath.Join(os.Getenv("JAVA_HOME"), "bin", tool), args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v: %s", tool, err, out)
		}
	}
	build("javac", "-proc:none", "-cp", core, "-d", classes, "../internal/runnerext/jvm/testdata/RecordingFixture.java")
	build("jar", "cf", filepath.Join(plugins, "fixture.jar"), "-C", classes, ".")
	t.Setenv("WMC_API_TOKEN", "must not be inherited")
	t.Setenv("SUPERMOCK_RECORDING_WIREMOCK_JAR", core)
	t.Setenv("SUPERMOCK_RECORDING_EXTENSIONS", plugins)
}
