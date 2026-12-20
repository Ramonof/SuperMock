package httpdelivery

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTransferProtocolAndStatus(t *testing.T) {
	for _, tc := range []struct {
		major, minor int
		method       string
		status       int
	}{
		{1, 0, "GET", 200}, {2, 0, "GET", 200}, {1, 1, "HEAD", 200}, {1, 1, "GET", 204}, {1, 1, "GET", 205}, {1, 1, "GET", 304},
	} {
		req := httptest.NewRequest(tc.method, "/", nil)
		req.ProtoMajor, req.ProtoMinor = tc.major, tc.minor
		out := httptest.NewRecorder()
		ServeHTTP(out, req, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tc.status) }), "always", false)
		if out.Header().Get("Transfer-Encoding") != "" || out.Code != tc.status {
			t.Error(tc, out.Code, out.Header())
		}
	}
}

func TestTransferManyWritesAndEmptyBody(t *testing.T) {
	for _, parts := range [][]string{nil, {"a", "bc", "def"}} {
		req := httptest.NewRequest("GET", "/", nil)
		out := httptest.NewRecorder()
		ServeHTTP(out, req, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "999")
			w.WriteHeader(202)
			for _, p := range parts {
				io.WriteString(w, p)
			}
		}), "never", true)
		resp := out.Result()
		if resp.StatusCode != 202 || resp.ContentLength != int64(out.Body.Len()) || (len(parts) > 0 && out.Body.String() != "abcdef") {
			t.Error(resp, out.Body.String())
		}
	}
}

func TestFinishBeforeCallback(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	out := httptest.NewRecorder()
	var size int
	ServeHTTP(out, req, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ready")
		Finish(w)
		size = out.Body.Len()
		if size == 0 || out.Result().ContentLength != int64(size) {
			t.Error("incomplete response before callback")
		}
	}), "never", false)
	if out.Body.Len() != size {
		t.Error("duplicate trailer")
	}
}
