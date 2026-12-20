package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const proxyBundle = `mappings:
  - request: {method: GET, url: /local}
    priority: 1
    response: {body: local}
  - request: {method: POST, urlPathPattern: /buy/a%2Fb}
    response:
      proxyBaseUrl: 'UPSTREAM/orders'
      additionalProxyRequestHeaders: {X-Item: '{{request.query.item}}'}
      removeProxyRequestHeaders: [x-private]
      headers: {X-Local: added}
      transformers: [response-template]
  - request: {method: GET, urlPath: /dynamic}
    response:
      proxyBaseUrl: 'http://{{request.query.peer}}/root'
      transformers: [response-template]
  - request: {method: GET, urlPath: /strip/path}
    response:
      proxyBaseUrl: 'UPSTREAM/replaced'
      proxyUrlPrefixToRemove: /strip
  - request: {method: GET, urlPath: /links}
    metadata: {supermockRewriteOriginHostname: true}
    response: {proxyBaseUrl: UPSTREAM}
  - request: {method: GET, urlPath: /wire-links}
    response: {proxyBaseUrl: UPSTREAM, transformers: [response-template, proxied-hostname-rewrite]}
  - request: {method: GET, urlPath: /gzip-links}
    response: {proxyBaseUrl: UPSTREAM, transformers: [proxied-hostname-rewrite]}
  - request: {method: GET, urlPath: /binary-links}
    metadata: {supermockRewriteOriginHostname: true}
    response: {proxyBaseUrl: UPSTREAM}
  - request: {method: ANY, urlPattern: '.*'}
    priority: 10
    response: {proxyBaseUrl: UPSTREAM}
`

func TestPlaybackProxyNative(t *testing.T) {
	checkProxyPlayback(t, func(dir, origin string) (string, string) {
		routes := startPlayback(t, 3, "--wiremock-dir", dir, "--admin-port=-1", "--allow-proxy-origin", origin)
		return routes["shop"], routes["Runner admin"]
	})
}

func TestRunnerExtensionsProxy(t *testing.T) {
	checkProxyPlayback(t, func(dir, origin string) (string, string) {
		_, routes := startExtensionFixture(t, dir, "--allow-proxy-origin", origin)
		return routes["Serving shop"], routes["Serving Runner admin"]
	})
}

func checkProxyPlayback(t *testing.T, start func(string, string) (string, string)) {
	t.Helper()
	var calls, denied atomic.Int32
	unapproved := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { denied.Add(1) }))
	defer unapproved.Close()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/orders/buy/a/b":
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != "\x00\xff" || r.Method != "POST" || r.RequestURI != "/orders/buy/a%2Fb?item=box&n=1&n=2" || r.Header.Get("X-Item") != "box" || r.Header.Get("X-Private") != "" || r.Header.Get("Authorization") != "" {
				t.Errorf("unexpected upstream request %s %s %v %q %v", r.Method, r.RequestURI, r.Header, body, err)
			}
			w.Header().Add("X-V", "one")
			w.Header().Add("X-V", "two")
			w.WriteHeader(207)
			w.Write([]byte{255, 0, 1})
		case "/links", "/wire-links", "/raw-links", "/binary-links", "/gzip-links":
			if r.URL.Path == "/binary-links" {
				w.Header().Set("Content-Type", "application/octet-stream")
			} else {
				w.Header().Set("Content-Type", "application/json")
			}
			w.Header().Set("Location", "http://"+r.Host+"/links/next")
			w.Header().Set("ETag", "original")
			var dst io.Writer = w
			if r.URL.Path == "/gzip-links" {
				w.Header().Set("Content-Encoding", "gzip")
				z := gzip.NewWriter(w)
				defer z.Close()
				dst = z
			}
			io.WriteString(dst, `{"self":"http://`+r.Host+`/links","other":"https://other.example/"}`)
		case "/redirect":
			http.Redirect(w, r, unapproved.URL, 307)
		default:
			io.WriteString(w, r.URL.Path)
		}
	}))
	defer up.Close()
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	writePlayback(t, dir, "other/stub-mappings.yaml", playbackBody("other"))
	bundle := strings.ReplaceAll(proxyBundle, "UPSTREAM", up.URL)
	writePlayback(t, dir, "shop/stub-mappings.yaml", bundle)
	base, admin := start(dir, up.URL)
	if got := playbackRequest(t, "GET", base+"/local", "", 200); got != "local" || calls.Load() != 0 {
		t.Fatal("higher priority stub not selected", got, calls.Load())
	}
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequest("POST", base+"/buy/a%2Fb?item=box&n=1&n=2", strings.NewReader("\x00\xff"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Item", "old")
	req.Header.Set("X-Private", "remove")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.StatusCode != 207 || string(raw) != "\xff\x00\x01" || strings.Join(res.Header.Values("X-V"), ",") != "one,two" || res.Header.Get("X-Local") != "added" {
		t.Fatal(res.StatusCode, res.Header, string(raw), err)
	}
	for path, want := range map[string]string{"/strip/path": "/replaced/path", "/fallback": "/fallback", "/dynamic?peer=" + strings.TrimPrefix(up.URL, "http://"): "/root/dynamic"} {
		if got := playbackRequest(t, "GET", base+path, "", 200); got != want {
			t.Fatal(path, got)
		}
	}
	playbackRequest(t, "GET", base+"/dynamic?peer="+strings.TrimPrefix(unapproved.URL, "http://"), "", 403)
	res, err = client.Get(base + "/redirect")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 307 || res.Header.Get("Location") != unapproved.URL || denied.Load() != 0 {
		t.Fatal(res.StatusCode, res.Header, denied.Load())
	}
	for _, tc := range []struct{ path, location, body, etag string }{
		{"/links", base, base, ""},
		{"/wire-links", base, base, ""},
		{"/gzip-links", base, base, ""},
		{"/raw-links", up.URL, up.URL, "original"},
		{"/binary-links", base, up.URL, "original"},
	} {
		req, err := http.NewRequest("GET", base+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "client-controlled.invalid"
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(res.Body)
		res.Body.Close()
		want := `{"self":"` + tc.body + `/links","other":"https://other.example/"}`
		if err != nil || res.StatusCode != 200 || res.Header.Get("Location") != tc.location+"/links/next" || res.Header.Get("ETag") != tc.etag || string(raw) != want {
			t.Fatal(tc.path, res.StatusCode, res.Header, string(raw), err)
		}
	}
	writePlayback(t, dir, "shop/stub-mappings.yaml", strings.Replace(bundle, "proxied-hostname-rewrite", "proxied-hostname-rewrite, proxied-hostname-rewrite", 1))
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 500)
	writePlayback(t, dir, "shop/stub-mappings.yaml", strings.Replace(bundle, "supermockRewriteOriginHostname: true", "supermockRewriteOriginHostname: invalid", 1))
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 500)
	writePlayback(t, dir, "shop/stub-mappings.yaml", strings.ReplaceAll(bundle, up.URL, unapproved.URL))
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 500)
	if got := playbackRequest(t, "GET", base+"/kept", "", 200); got != "/kept" || denied.Load() != 0 {
		t.Fatal(got, denied.Load())
	}
}

func TestPlaybackProxyPermissionIsLocal(t *testing.T) {
	if _, err := (modeRequest{Mode: "serve", Config: map[string]string{"allow-proxy-origin": "http://localhost"}}).prepare(io.Discard); err == nil {
		t.Fatal("admin enabled outbound traffic")
	}
	t.Setenv("WMC_RUN_ALLOW_PROXY_ORIGIN", "http://localhost")
	cfg, err := playbackFlags(nil, io.Discard, true)
	if err != nil || len(cfg.proxyOrigins) != 0 {
		t.Fatal(cfg, err)
	}
}

func TestRunnerExtensionsLoaderProxyOrigins(t *testing.T) {
	dir := setupLocalCSV(t)
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		io.WriteString(w, r.URL.Path)
	}))
	defer upstream.Close()
	_, routes := startExtensionFixtureWith(t, dir, []string{"fixture.Fixture$ProxyLoader"}, "--allow-proxy-origin", upstream.URL)
	base := routes["Serving shop"]
	reload := routes["Serving Runner admin"] + "/v1/serve/reload"
	route := base + "/loaded-proxy?peer=" + strings.TrimPrefix(upstream.URL, "http://")
	if got := playbackRequest(t, "GET", route, "", 200); got != "/v1/loaded-proxy" {
		t.Fatal(got)
	}
	playbackRequest(t, "GET", base+"/loaded-proxy?peer=unapproved.invalid", "", 403)
	writePlayback(t, dir, "shop/stub-mappings.yaml", "mappings: []\n")
	playbackRequest(t, "POST", reload, "", 500)
	if got := playbackRequest(t, "GET", route, "", 200); got != "/v1/loaded-proxy" {
		t.Fatal(got)
	}
	playbackRequest(t, "GET", base+"/ping", "", 200)
	playbackRequest(t, "POST", reload, "", 200)
	if got := playbackRequest(t, "GET", route, "", 200); got != "/v3/loaded-proxy" {
		t.Fatal(got)
	}
	playbackRequest(t, "GET", base+"/ping", "", 404)
	if hits.Load() != 3 {
		t.Fatal(hits.Load())
	}
}

func TestRunnerExtensionsTransformedProxy(t *testing.T) {
	var hits atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		io.WriteString(w, r.URL.Path)
	})
	up := httptest.NewServer(handler)
	defer up.Close()
	other := httptest.NewServer(handler)
	defer other.Close()
	for _, tc := range []struct {
		name   string
		flags  []string
		status int
	}{
		{"disabled", nil, 403},
		{"restricted", []string{"--allow-proxy-origin", up.URL}, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
			for _, service := range []string{"shop", "other"} {
				writePlayback(t, dir, service+"/stub-mappings.yaml", "mappings:\n  - request: {method: GET, url: /generated}\n    response: {status: 200, transformers: [fixture-forward]}\n")
			}
			_, routes := startExtensionFixtureWith(t, dir, []string{"fixture.Fixture$TransformProxy"}, tc.flags...)
			check := func(target string, want int) {
				t.Helper()
				req, err := http.NewRequest("GET", routes["Serving shop"]+"/generated", nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("X-Fixture-Upstream", target)
				before := hits.Load()
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				body, err := io.ReadAll(resp.Body)
				if err != nil || resp.StatusCode != want || (want == 200 && string(body) != "/generated") {
					t.Fatalf("got %d %q, want %d, err %v", resp.StatusCode, body, want, err)
				}
				var wantHits int32
				if want == http.StatusOK {
					wantHits = 1
				}
				if got := hits.Load() - before; got != wantHits {
					t.Fatalf("upstream received %d requests, want %d", got, wantHits)
				}
			}
			check(other.URL, 403)
			check(up.URL, tc.status)
		})
	}
}
