package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRESTServerAllowsMaximumMockDelay(t *testing.T) {
	server := newRESTHTTPServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(120 * time.Millisecond)
		w.WriteHeader(http.StatusCreated)
	}))
	if server.WriteTimeout < server.ReadTimeout+120*time.Second {
		t.Fatalf("write deadline %s cannot accommodate full delay after reading request", server.WriteTimeout)
	}
	// Scale the configured deadlines to exercise a delayed response on a real socket.
	ts := httptest.NewUnstartedServer(server.Handler)
	ts.Config.WriteTimeout = server.WriteTimeout / 1000
	ts.Start()
	defer ts.Close()
	response, err := ts.Client().Get(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatal(response.Status)
	}
}
