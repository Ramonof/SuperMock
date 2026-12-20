package runnerext

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/runnerproxy"
	"SuperStub/internal/services/rest"
)

func TestWorkerWebhookPermissionsAndSnapshot(t *testing.T) {
	calls := make(chan string, 2)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		calls <- r.URL.Path + "|" + string(b)
		w.WriteHeader(204)
	}))
	defer sink.Close()
	var origins runnerproxy.Origins
	if err := origins.Add(sink.URL); err != nil {
		t.Fatal(err)
	}
	e := &Engine{proxyOrigins: origins}
	group := `{"one":[{"method":"POST","url":"` + sink.URL + `/events/{{originalRequest.path.code}}","body":"{{data.items.0.product}}"}]}`
	if _, err := e.callbacks([]byte(group)); err == nil {
		t.Fatal("proxy permission authorized a webhook")
	}
	e.webhooks = rest.NewPlaybackWebhooks(origins)
	defer e.webhooks.Close()
	for _, raw := range []string{
		strings.Replace(group, sink.URL, "https://denied.test", 1),
		strings.Replace(group, `"method"`, `"extra":1,"method"`, 1),
		strings.Replace(group, `"method"`, `"headers":{"Host":"other"},"method"`, 1),
	} {
		if _, err := e.callbacks([]byte(raw)); err == nil {
			t.Fatal(raw)
		}
	}
	const event = `{"mapping":"one","url":"/p/123","method":"GET","params":{"code":"123"},"rows":"[{\"product\":\"apple\"}]"}`
	replies := "@" + group + "\n" + `{"status":200}
&` + event + `
{"status":200}
{"status":200}
`
	e.gate = make(chan struct{}, 1)
	e.input = new(loaderInput)
	e.output = bufio.NewScanner(strings.NewReader(replies))
	empty := []byte(`{"mappings":[]}`)
	ctx := context.Background()
	if err := e.Load(ctx, empty); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(event, "one", "other", 1),
		strings.Replace(event, `"method"`, `"headers":{"X-Supermock-Webhook-Hop":["1"]},"method"`, 1),
	} {
		if e.prepareCallbacks([]byte(bad)) != nil {
			t.Fatal("unexpected delivery", bad)
		}
	}
	reply, err := e.send(ctx, 'R', []byte("{}"), nil)
	if err != nil || reply.callbacks == nil {
		t.Fatal(err)
	}
	if err = e.Load(ctx, empty); err != nil || e.prepareCallbacks([]byte(event)) != nil {
		t.Fatal("stale callback", err)
	}
	reply.callbacks()
	select {
	case got := <-calls:
		if got != "/events/123|apple" {
			t.Fatal(got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no delivery")
	}
}
