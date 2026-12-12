package rest

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestExactURLPreservesRequestTargetAcrossFormats(t *testing.T) {
	for _, tc := range []struct {
		target, request string
		ok              bool
	}{
		{"/orders?a=1&a=2", "/projects/7/orders?a=1&a=2", true},
		{"/orders?a=1&a=2", "/projects/7/orders?a=2&a=1", false},
		{"/orders", "/projects/7/orders?", false},
		{"/orders", "/projects/7/orders/", false},
		{"/a%2Fb?q=x%20y", "/pro%6Aects/%37/a%2Fb?q=x%20y", true},
		{"/a%2Fb?q=x%20y", "/projects/7/a/b?q=x%20y", false},
		{"/a%2Fb?q=x%20y", "/projects/7/a%2Fb?q=x+y", false},
		{"/?x=1", "/projects/7?x=1", true},
	} {
		m := wireMapping{Request: &wireRequest{URL: wireURL(tc.target), Method: "GET"}, Response: &wireResponse{}}
		s, err := m.stub(7)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(variantFromStub(s))
		if err != nil {
			t.Fatal(err)
		}
		var v openAPIVariant
		if err := json.Unmarshal(data, &v); err != nil {
			t.Fatal(err)
		}
		s = v.stub(7, s.Path, "GET")
		out, err := mappingFromStub(s)
		if err != nil || out.Request.URL != m.Request.URL || out.Request.Pattern != "" || out.Request.Path != "" {
			t.Fatalf("export: %+v %v", out, err)
		}
		s.ID, s.ResponseBody = 3, "exact"
		wide := models.RestStub{ID: 1, Method: "GET", Path: "*", Type: "text", ResponseBody: "other"}
		path := wide
		path.ID, path.Path = 2, "/orders"
		service := newTestService(&testStore{stubs: []models.RestStub{wide, path, s}})
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", tc.request, nil))
		if w.Code != 200 || (w.Body.String() == "exact") != tc.ok {
			t.Errorf("rule %s request %s: %d %q", tc.target, tc.request, w.Code, w.Body.String())
		}
	}
}

func TestInvalidExactURL(t *testing.T) {
	for _, value := range []string{"", "https://example.org/", "/p#fragment", "/p?q=a b", "/bad%zz"} {
		if _, err := models.NewExactURL(value); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
	for _, req := range []wireRequest{{URL: "/exact", Path: "/p"}, {URL: "/exact", Pattern: ".*"}, {URL: "/exact", Template: "/{p}"}} {
		if _, err := (wireMapping{Request: &req, Response: &wireResponse{}}).stub(1); err == nil {
			t.Errorf("accepted multiple paths: %+v", req)
		}
	}
}

func TestRegexURLModesRouteAfterRoundTrip(t *testing.T) {
	input := []wireRequest{
		{Method: "GET", Pattern: `/reports/[0-9]+\?page=[0-9]+`},
		{Method: "GET", PathPattern: `/reports/[0-9]|/reports/[0-9]+`},
	}
	stubs := []models.RestStub{{ID: 1, Path: "*", Method: "GET", Type: "text", ResponseBody: "fallback"}}
	for i, request := range input {
		s, err := (wireMapping{Request: &request, Response: &wireResponse{}}).stub(7)
		if err != nil {
			t.Fatal(err)
		}
		payload, err := json.Marshal(variantFromStub(s))
		if err != nil {
			t.Fatal(err)
		}
		var v openAPIVariant
		if err := json.Unmarshal(payload, &v); err != nil {
			t.Fatal(err)
		}
		s = v.stub(7, s.Path, s.Method)
		m, err := mappingFromStub(s)
		if err != nil || m.Request.Pattern != request.Pattern || m.Request.PathPattern != request.PathPattern || m.Request.Path != "" {
			t.Fatalf("export %+v %v", m, err)
		}
		s.ID = i + 2
		s.ResponseBody = []string{"full", "path"}[i]
		stubs = append(stubs, s)
	}
	exact := stubs[0]
	exact.ID, exact.Path, exact.ResponseBody = 4, "/reports/1", "literal"
	service := newTestService(&testStore{stubs: append(stubs, exact)})
	for url, want := range map[string]string{
		"/reports/12?page=22": "full", "/reports/12?page=22&extra=1": "path",
		"/reports/123": "path", "/reports/1?page=1": "literal", "/x/reports/12": "fallback",
		"/reports/21/": "fallback", "/reports/1%2F2": "fallback",
	} {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/7"+url, nil))
		if w.Code != 200 || w.Body.String() != want {
			t.Errorf("%s: %d %s, want %s", url, w.Code, w.Body.String(), want)
		}
	}
	for _, req := range []wireRequest{{PathPattern: "("}, {Pattern: "a)|foo(?:b"}, {PathPattern: "/good", URL: "/good"}, {PathPattern: "/good", Template: "/good"}, {PathPattern: ".*", Pattern: ".*"}} {
		if _, err := (wireMapping{Request: &req, Response: &wireResponse{}}).stub(7); err == nil {
			t.Errorf("accepted invalid URL matcher %+v", req)
		}
	}
}
