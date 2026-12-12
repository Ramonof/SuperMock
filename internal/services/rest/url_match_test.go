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
