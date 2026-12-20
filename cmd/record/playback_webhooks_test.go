package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const localCallback = `mappings:
  - request: {method: POST, urlPath: /pay}
    response: {status: 202, body: accepted}
    serveEventListeners:
      - name: webhook
        parameters:
          method: POST
          url: 'TARGET/received/{{originalRequest.query.id}}'
          headers: {X-Client: '{{originalRequest.query.client}}'}
          body: '{{originalRequest.body}}'
          delay: {type: fixed, milliseconds: 10}
`

func TestPlaybackWebhookReload(t *testing.T)         { testWebhookReload(t, false) }
func TestRunnerExtensionsWebhookReload(t *testing.T) { testWebhookReload(t, true) }

func testWebhookReload(t *testing.T, java bool) {
	dir := t.TempDir()
	var denied atomic.Int32
	bad := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { denied.Add(1) }))
	defer bad.Close()
	calls := make(chan string, 8)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls <- strings.Join([]string{r.Method, r.URL.Path, r.Header.Get("X-Client"), r.Header.Get("X-Supermock-Webhook-Hop"), string(body)}, "|")
		http.Redirect(w, r, bad.URL, 307)
	}))
	defer receiver.Close()
	if java {
		dir = setupLocalCSV(t)
	} else {
		writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n")
	}
	write := func(target string) {
		writePlayback(t, dir, "shop/stub-mappings.yaml", strings.Replace(localCallback, "TARGET", target, 1))
	}
	write(receiver.URL)
	var routes map[string]string
	if java {
		_, addresses := startExtensionFixture(t, dir, "--allow-webhook-origin", receiver.URL)
		routes = map[string]string{"shop": addresses["Serving shop"], "Runner admin": addresses["Serving Runner admin"]}
	} else {
		routes = startPlayback(t, 2, "--wiremock-dir", dir, "--admin-port=-1", "--allow-webhook-origin", receiver.URL)
	}
	send := func(q string) {
		if got := playbackRequest(t, "POST", routes["shop"]+"/pay?id=7&client=abc"+q, "apple", 202); got != "accepted" {
			t.Fatal(got)
		}
	}
	check := func() {
		t.Helper()
		select {
		case call := <-calls:
			if call != "POST|/received/7|abc|1|apple" {
				t.Fatal(call)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("webhook did not arrive")
		}
	}
	send("")
	check()
	reload := routes["Runner admin"] + "/v1/serve/reload"
	write(bad.URL)
	playbackRequest(t, "POST", reload, "", 500)
	send("")
	check()
	write("http://{{originalRequest.query.peer}}")
	playbackRequest(t, "POST", reload, "", 200)
	send("&peer=" + strings.TrimPrefix(bad.URL, "http://"))
	send("&peer=" + strings.TrimPrefix(receiver.URL, "http://"))
	check()
	if java {
		const legacy = `mappings:
  - request:
      method: GET
      url: /filtered
      customMatcher:
        name: data-exists
        parameters: {id: stock, query: "sku = '{{request.headers.X-Product}}'"}
    response: {status: 204}
    postServeActions:
      webhook:
        method: POST
        url: 'TARGET/received/7'
        headers: {X-Client: abc}
        body: '{{originalRequest.headers.X-Product}}|{{data.items.0.price}}'
`
		writePlayback(t, dir, "shop/stub-mappings.yaml", strings.Replace(legacy, "TARGET", receiver.URL, 1))
		writePlayback(t, dir, "shop/rate-limits.yaml", "rateLimits: {once: {rate: 1, unit: days}}\ndefault: once")
		playbackRequest(t, "POST", reload, "", 200)
		playbackRequest(t, "GET", routes["shop"]+"/filtered", "", 204)
		playbackRequest(t, "GET", routes["shop"]+"/filtered", "", 429)
		select {
		case got := <-calls:
			if got != "POST|/received/7|abc|1|box|7.25" {
				t.Fatal(got)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("missing legacy webhook")
		}
		select {
		case extra := <-calls:
			t.Fatal("duplicate or denied webhook", extra)
		case <-time.After(100 * time.Millisecond):
		}
	}
	if denied.Load() != 0 {
		t.Fatal("followed a redirect or contacted an unapproved host")
	}
}

func TestPlaybackWebhookPermissions(t *testing.T) {
	dir := t.TempDir()
	const target = "https://notify.example.test"
	t.Setenv("SUPERMOCK_WEBHOOK_ORIGINS", target)
	t.Setenv("WMC_RUN_ALLOW_WEBHOOK_ORIGIN", target)
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n")
	writePlayback(t, dir, "shop/stub-mappings.yaml", strings.Replace(localCallback, "TARGET", target, 1))
	for _, serve := range []bool{false, true} {
		load := func(args ...string) error {
			cfg, err := playbackFlags(append([]string{"--wiremock-dir", dir}, args...), io.Discard, serve)
			if err != nil {
				return err
			}
			_, err = preparePlayback(cfg, io.Discard)
			return err
		}
		if load() == nil || load("--allow-proxy-origin", target) == nil || load("--allow-webhook-origin", target+"/callback") == nil || load("--allow-webhook-origin", "https://different.test") == nil {
			t.Fatal("accepted missing or invalid permission", serve)
		}
		if err := load("--allow-webhook-origin", "https://different.test", "--allow-webhook-origin", target+":443"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := (modeRequest{Mode: "serve", Config: map[string]string{"allow-webhook-origin": target}}).prepare(io.Discard); err == nil {
		t.Fatal("HTTP caller changed permissions")
	}
	if _, err := playbackFlags([]string{"--wiremock-jar", "runner.jar", "--allow-webhook-origin", target}, io.Discard, true); err != nil {
		t.Fatal(err)
	}
}

func TestRunnerExtensionsWebhookNeedsSeparatePermission(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	writePlayback(t, dir, "shop/stub-mappings.yaml", "mappings: []")
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	const target = "https://notify.example.test"
	_, routes := startExtensionFixture(t, dir, "--allow-proxy-origin", target)
	writePlayback(t, dir, "shop/stub-mappings.yaml", strings.Replace(localCallback, "TARGET", target, 1))
	playbackRequest(t, "POST", routes["Serving Runner admin"]+"/v1/serve/reload", "", 500)
	playbackRequest(t, "POST", routes["Serving shop"]+"/pay", "", 404)
}
