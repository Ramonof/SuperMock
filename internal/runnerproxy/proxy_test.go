package runnerproxy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRunnerProxyOrigins(t *testing.T) {
	var o Origins
	for _, bad := range []string{"", "ftp://example.org", "http://", "http://example.org:0", "http://example.org:99999", "http://example.org:", "https://user:pw@example.org", "http://example.org/path", "http://example.org?", "http://example.org#", "https://*.example.org", "http://example.org/%2F"} {
		if o.Add(bad) == nil {
			t.Errorf("allowed %q", bad)
		}
	}
	if o.ValidateBase("http://{{request.query.host}}", true) == nil {
		t.Fatal("template enabled without permission")
	}
	for _, origin := range []string{"https://Example.org/", "http://[::1]:8080"} {
		if err := o.Add(origin); err != nil {
			t.Fatal(err)
		}
	}
	for _, base := range []string{"https://example.org:443/v1", "http://[::1]:8080", "https://example.org/{{request.path.code}}"} {
		if err := o.ValidateBase(base, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, base := range []string{"https://example.org:444", "https://example.org.evil", "http://example.org", "https://user@example.org", "https://example.org/path?q=a", "https://example.org/{{request.path.code}}"} {
		if err := o.ValidateBase(base, false); err == nil {
			t.Fatal(base)
		}
	}
}

func TestRunnerProxyForward(t *testing.T) {
	var hits atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("X-Private") != "" || r.Header.Get("Proxy-Authorization") != "" || r.Header.Get(Hop) != "1" || r.Header.Get("X-Keep") != "ok" || r.Host == "fake" {
			t.Errorf("unexpected headers %v", r.Header)
		}
		w.Header().Set("Connection", "X-Transport")
		w.Header().Set("X-Transport", "hidden")
		w.Header().Add("Set-Cookie", "a=1")
		w.Header().Add("Set-Cookie", "b=2")
		w.WriteHeader(201)
		io.Copy(w, r.Body)
	}))
	defer up.Close()
	var origins Origins
	q := Request{URL: up.URL + "/x", Method: "PATCH", Headers: http.Header{"Connection": {"X-Private"}, "X-Private": {"bad"}, "Host": {"fake"}, "Proxy-Authorization": {"bad"}, "X-Keep": {"ok"}}, Body: []byte("echo")}
	ctx := context.Background()
	if res := origins.Forward(ctx, q); res.Status != 403 {
		t.Fatal(res)
	}
	if err := origins.Add(up.URL); err != nil {
		t.Fatal(err)
	}
	res := origins.Forward(ctx, q)
	if res.Status != 201 || string(res.Body) != "echo" || res.Headers.Get("X-Transport") != "" || strings.Join(res.Headers.Values("Set-Cookie"), ",") != "a=1,b=2" {
		t.Fatal(res)
	}
	q.Method = "CONNECT"
	if res := origins.Forward(ctx, q); res.Status != 405 {
		t.Fatal(res)
	}
	q.Method = "GET"
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if res := origins.Forward(ctx, q); res.Status != 502 || strings.Contains(string(res.Body), up.URL) || hits.Load() != 1 {
		t.Fatal(res, hits.Load())
	}
}
