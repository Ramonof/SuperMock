package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestBrowserLoginRequestBoundary(t *testing.T) {
	calls := 0
	b := &browserLogin{host: "127.0.0.1:4242", path: "/login/once", endpoint: "https://example.test", done: make(chan loginResult, 1),
		login: func(_ context.Context, name, pass string) (cliIdentity, error) {
			calls++
			if pass != "ok" {
				return cliIdentity{}, errors.New("private diagnostic")
			}
			return cliIdentity{Username: name}, nil
		}}
	origin := "http://" + b.host
	good := "action=login&user=%3Cuser%3E&password=ok"
	for _, tc := range []struct {
		host, path, source, body string
		status                   int
	}{
		{"outside.test", b.path, origin, good, 404},
		{b.host, "/login/other", origin, good, 404},
		{b.host, b.path, "https://foreign.test", good, 403},
		{b.host, b.path, "", good, 403},
		{b.host, b.path, "null", good, 403},
		{b.host, b.path, origin, good + "&user=other", 400},
		{b.host, b.path, origin, good + strings.Repeat("a", 4096), 400},
		{b.host, b.path, origin, "action=login&user=me&password=private", 200},
		{b.host, b.path, origin, good, 200},
		{b.host, b.path, origin, good, 410},
	} {
		req := httptest.NewRequest("POST", "http://"+tc.host+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", tc.source)
		w := httptest.NewRecorder()
		b.ServeHTTP(w, req)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), "<user>") {
			t.Fatalf("unexpected status or disclosure: %d, expected %d", w.Code, tc.status)
		}
	}
	if len(b.done) != 1 || calls != 2 {
		t.Fatal("incorrect number of authentications", calls)
	}
}

func TestBrowserLoginRoundTrip(t *testing.T) {
	testConfig(t)
	endpoint := cliLoginServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	links := make(chan string, 1)
	finished := make(chan loginResult, 1)
	go func() {
		account, err := runLoopbackLogin(ctx, io.Discard, func(link string) error { links <- link; return nil },
			&browserLogin{endpoint: endpoint, login: func(ctx context.Context, user, pass string) (cliIdentity, error) {
				identity, _, err := loginWithPassword(ctx, endpoint, user, pass)
				return identity, err
			}})
		finished <- loginResult{account, err}
	}()
	var link string
	select {
	case link = <-links:
	case <-ctx.Done():
		t.Fatal("missing browser URL")
	}
	u, err := url.Parse(link)
	if err != nil || u.Hostname() != "127.0.0.1" || !strings.HasPrefix(u.Path, "/login/") {
		t.Fatal("unsafe URL")
	}
	response, err := http.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	page, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != 200 || response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("Referrer-Policy") != "origin" || !strings.Contains(response.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") || !bytes.Contains(page, []byte(endpoint)) {
		t.Fatal("invalid login page")
	}
	form := url.Values{"action": {"login"}, "user": {"operator"}, "password": {"secret with spaces "}}
	req, err := http.NewRequestWithContext(ctx, "POST", link, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://"+u.Host)
	response, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	page, err = io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || !bytes.Contains(page, []byte("Signed in")) || bytes.Contains(page, []byte("secret with spaces")) {
		t.Fatal("login failed")
	}
	select {
	case result := <-finished:
		if result.err != nil || result.account.Username != "operator" {
			t.Fatal(result.err)
		}
	case <-ctx.Done():
		t.Fatal("browser listener still running")
	}
}

func TestBrowserLoginExplicitEmptyUser(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := loginCommand(ctx, []string{"--user=", "--no-browser"}, strings.NewReader(""), io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "usage:") {
		t.Fatal(err)
	}
}

func TestBrowserLoginCancel(t *testing.T) {
	b := browserLogin{host: "127.0.0.1:4545", path: "/login/x", done: make(chan loginResult, 1)}
	r := httptest.NewRequest("POST", "http://"+b.host+b.path, strings.NewReader("action=cancel"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "http://"+b.host)
	b.ServeHTTP(httptest.NewRecorder(), r)
	if len(b.done) != 1 || (<-b.done).err == nil {
		t.Fatal("cancelled login accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := runLoopbackLogin(ctx, io.Discard, nil, &browserLogin{endpoint: "http://localhost"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestBrowserLoginCannotSaveSession(t *testing.T) {
	b := browserLogin{host: "127.0.0.1:4242", path: "/login/once", done: make(chan loginResult, 1),
		login: func(context.Context, string, string) (cliIdentity, error) {
			return cliIdentity{}, errors.Join(errSaveSession, errors.New("private path"))
		}}
	req := httptest.NewRequest("POST", "http://"+b.host+b.path, strings.NewReader("action=login&user=me&password=ok"))
	req.Header.Set("Origin", "http://"+b.host)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	b.ServeHTTP(w, req)
	if len(b.done) != 1 || !errors.Is((<-b.done).err, errSaveSession) || !strings.Contains(w.Body.String(), "Session was not saved") || strings.Contains(w.Body.String(), "private path") || strings.Contains(w.Body.String(), "<form") {
		t.Fatal("login did not report a terminal save error safely")
	}
}
