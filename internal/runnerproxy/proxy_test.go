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

func TestRunnerProxyRewriteTLSAndRanges(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		link := "http://" + r.Host + "/path?x=1"
		w.Header().Set("Location", link)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", "old")
		if r.Header.Get("Range") != "" {
			w.WriteHeader(206)
		} else if r.Header.Get("Accept-Encoding") != "identity" {
			t.Error("expected uncompressed text")
		}
		io.WriteString(w, link)
	}))
	defer up.Close()
	var origins Origins
	if err := origins.Add(up.URL); err != nil {
		t.Fatal(err)
	}
	local := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res := origins.Forward(ListenerContext(r), Request{URL: up.URL + "/path", Method: "GET", Headers: r.Header, Rewrite: true})
		for k, vs := range res.Headers {
			w.Header()[k] = vs
		}
		w.WriteHeader(res.Status)
		w.Write(res.Body)
	}))
	defer local.Close()
	for _, partial := range []bool{false, true} {
		r, err := http.NewRequest("GET", local.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		want, status, etag := local.URL, 200, ""
		if partial {
			r.Header.Set("Range", "bytes=0-")
			want, status, etag = up.URL, 206, "old"
		}
		res, err := local.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != status || res.Header.Get("ETag") != etag || res.Header.Get("Location") != local.URL+"/path?x=1" || string(body) != want+"/path?x=1" {
			t.Fatal(res.StatusCode, res.Header, string(body), err)
		}
	}
}

func TestQueryForwardUsesConfiguredOriginsAndRetainsBody(t *testing.T) {
	var hits atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != "QUERY" || r.URL.RequestURI() != "/stock?unit=box" || r.Header.Get("Proxy-Authorization") != "" || r.Header.Get("X-Mode") != "test" {
			t.Error("unexpected proxy request", r.Method, r.URL, r.Header)
		}
		io.Copy(w, r.Body)
	}))
	defer up.Close()
	var origins Origins
	q := Request{URL: up.URL + "/stock?unit=box", Method: "QUERY", Headers: http.Header{"Proxy-Authorization": {"test-secret"}, "X-Mode": {"test"}}, Body: []byte("sku=123")}
	if got := origins.Forward(context.Background(), q); got.Status != 403 {
		t.Fatal(got)
	}
	if err := origins.Add(up.URL); err != nil {
		t.Fatal(err)
	}
	if got := origins.Forward(context.Background(), q); got.Status != 200 || string(got.Body) != "sku=123" {
		t.Fatal(got)
	}
	for _, method := range []string{"TRACE", "CONNECT", "ANY", "query"} {
		q.Method = method
		if got := origins.Forward(context.Background(), q); got.Status != 405 {
			t.Fatal(method, got)
		}
	}
	if hits.Load() != 1 {
		t.Fatal(hits.Load())
	}
}
