package rest

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestMountebankAllowCORS(t *testing.T) {
	const doc = `{"protocol":"https","allowCORS":true,"defaultResponse":{"statusCode":409,"body":"default"},
	"stubs":[{"predicates":[{"equals":{"path":"/items"}}],"responses":[
	{"is":{"body":"echo TOKEN","headers":{"access-control-allow-origin":"fixed","X-Keep":["one","two"]}},
	"behaviors":[{"copy":{"from":"path","into":"TOKEN","using":{"method":"regex","selector":"items"}}}]}]}]}`
	for _, enabled := range []bool{true, false} {
		document := doc
		if !enabled {
			document = strings.Replace(doc, "true", "false", 1)
		}
		data, n, err := PrepareMountebankImport([]byte(document), 1, 0)
		if err != nil || n != 2 {
			t.Fatal(n, err)
		}
		store := &testStore{}
		if out := importMB(store, string(data), ""); out.Code != 200 || len(store.saved) != 2 {
			t.Fatal(out.Code, out.Body.String())
		}
		for i, row := range store.saved {
			if enabled {
				if row.RequestConditions == nil || !row.RequestConditions.MountebankCORS {
					t.Fatal(row)
				}
				if _, err := mappingFromStub(row); err == nil {
					t.Fatal("lost CORS during export")
				}
				id := importRouteKey(row)
				raw, err := row.RequestConditions.Value()
				if err != nil {
					t.Fatal(err)
				}
				var cond models.RequestConditions
				if err = cond.Scan(raw); err != nil || !cond.MountebankCORS {
					t.Fatal(err, cond)
				}
				store.saved[i].RequestConditions = &cond
				row.RequestConditions.MountebankCORS = false
				if importRouteKey(row) != id {
					t.Fatal("response option changed route")
				}
			}
		}
		store.stubs = store.saved
		s := newTestService(store)
		for _, tc := range []struct {
			method, path, body string
			status             int
		}{
			{"OPTIONS", "/items", "echo items", 409},
			{"GET", "/items", "echo items", 409}, {"OPTIONS", "/other", "default", 409},
		} {
			r := httptest.NewRequest(tc.method, "/projects/1"+tc.path, nil)
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("Access-Control-Request-Method", "PATCH")
			r.Header.Add("Access-Control-Request-Headers", "X-Id")
			r.Header.Add("Access-Control-Request-Headers", "X-Plan")
			out := httptest.NewRecorder()
			s.ServeStub(out, r)
			h := out.Header()
			if out.Code != tc.status || out.Body.String() != tc.body || h.Get("Access-Control-Allow-Credentials") != "" {
				t.Fatal(tc, out.Code, out.Body.String(), h)
			}
			origin, method, headers := "", "", ""
			if tc.body == "echo items" {
				origin = "fixed"
				if len(h.Values("X-Keep")) != 2 {
					t.Fatal(h)
				}
			}
			if enabled && tc.method == "OPTIONS" {
				origin, method, headers = "https://example.test", "PATCH", "X-Id, X-Plan"
			}
			if h.Get("Access-Control-Allow-Origin") != origin || h.Get("Access-Control-Allow-Methods") != method || h.Get("Access-Control-Allow-Headers") != headers {
				t.Fatal(enabled, tc, h)
			}
		}
	}
}

func TestMountebankIncompletePreflightPreservesHeaders(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"Origin", ""}, {"Access-Control-Request-Method", ""}, {"Access-Control-Request-Headers", ""},
		{"Origin", "a\r\nX-Fake: y"}, {"Access-Control-Request-Headers", "X-Id, bad name"},
		{"Access-Control-Request-Method", "POST,GET"},
	} {
		r := httptest.NewRequest("OPTIONS", "/", nil)
		r.Header.Set("Origin", "https://example.test")
		r.Header.Set("Access-Control-Request-Method", "DELETE")
		r.Header.Set("Access-Control-Request-Headers", "X-Id")
		r.Header.Set(tc.key, tc.value)
		dst := http.Header{"Access-Control-Allow-Origin": {"fixed"}}
		applyMountebankCORS(dst, r)
		if len(dst) != 1 || dst.Get("Access-Control-Allow-Origin") != "fixed" {
			t.Fatal(tc, dst)
		}
	}
}
