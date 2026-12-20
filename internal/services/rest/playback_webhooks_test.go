package rest

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/runnerproxy"
)

func TestPlaybackWebhookSession(t *testing.T) {
	started, closed := make(chan struct{}), make(chan struct{})
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if r.URL.Path != "/running" {
			t.Error("delayed delivery was not cancelled")
			return
		}
		close(started)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
			t.Error("running callback was not cancelled")
		}
		close(closed)
	}))
	defer target.Close()
	var origins runnerproxy.Origins
	if err := origins.Add(target.URL); err != nil {
		t.Fatal(err)
	}
	session := NewPlaybackWebhooks(origins)
	defer session.Close()
	clear(origins)
	bundle := fmt.Sprintf(`{"mappings":[{"request":{"method":"POST","urlPath":"/begin"},"response":{"status":202},
        "serveEventListeners":[{"name":"webhook","parameters":{"method":"POST","url":"%s/running","body":"{{originalRequest.body}}"}}],
        "postServeActions":{"webhook":{"method":"POST","url":"%s/delayed","delay":{"type":"fixed","milliseconds":30000}}}
    }]}`, target.URL, target.URL)
	handler, err := NewPlaybackWithOptions([]byte(bundle), PlaybackOptions{Webhooks: session})
	if err != nil {
		t.Fatal(err)
	}
	send := func(hop string) {
		req := httptest.NewRequest("POST", "/begin", strings.NewReader("order"))
		if hop != "" {
			req.Header.Set(webhookHop, hop)
		}
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		if out.Code != 202 {
			t.Fatal(out.Code, out.Body)
		}
	}
	send("1")
	if len(session.dispatcher.slots) != 0 {
		t.Fatal("recursive delivery scheduled")
	}
	send("")
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("no callback")
	}
	if len(session.dispatcher.slots) != 2 {
		t.Fatal("pending and active deliveries must share a limit")
	}
	session.Close()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("callback did not stop")
	}
	deadline := time.Now().Add(time.Second)
	for len(session.dispatcher.slots) > 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(session.dispatcher.slots) != 0 {
		t.Fatal("delayed callback still pending")
	}
}

func TestPlaybackWebhookOriginAfterRendering(t *testing.T) {
	var allowed runnerproxy.Origins
	if err := allowed.Add("https://allowed.example"); err != nil {
		t.Fatal(err)
	}
	session := NewPlaybackWebhooks(allowed)
	defer session.Close()
	if err := allowed.Add("https://other.example"); err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"mappings":[{"request":{"urlPath":"/call"},"response":{"status":202},"postServeActions":{"webhook":{"method":"POST","url":"https://{{originalRequest.query.peer}}/path"}}}]}`)
	if _, err := NewPlaybackWithProxy(data, nil, nil, allowed); err == nil {
		t.Fatal("proxy permission also enabled webhook")
	}
	h, err := NewPlaybackWithOptions(data, PlaybackOptions{ProxyOrigins: allowed, Webhooks: session})
	if err != nil {
		t.Fatal(err)
	}
	for _, peer := range []string{"other.example", "allowed.example:8443", "allowed.example@other.example"} {
		response := httptest.NewRecorder()
		h.ServeHTTP(response, httptest.NewRequest("GET", "/call?peer="+peer, nil))
		if response.Code != 202 || len(session.dispatcher.slots) != 0 {
			t.Fatal(peer, response.Code, "unexpected callback")
		}
	}
	proxy := []byte(`{"mappings":[{"request":{"urlPath":"/proxy"},"response":{"proxyBaseUrl":"https://allowed.example"}}]}`)
	if _, err := NewPlaybackWithOptions(proxy, PlaybackOptions{Webhooks: session}); err == nil {
		t.Fatal("webhook permission also enabled proxy")
	}
}
