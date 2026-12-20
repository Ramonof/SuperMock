package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func testSSOStart(callback string) cliSSO {
	state, verifier := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	q := url.Values{"state": {state}, "client_id": {"cli"}, "nonce": {oauth2.GenerateVerifier()}, "redirect_uri": {callback}, "response_type": {"code"}, "code_challenge_method": {"S256"}, "code_challenge": {oauth2.S256ChallengeFromVerifier(verifier)}}
	return cliSSO{AuthorizationURL: "https://id.example/authorize?" + q.Encode(), State: state, Verifier: verifier}
}

func TestCLISSOAuthorizationBoundary(t *testing.T) {
	good := testSSOStart("http://127.0.0.1:38719/cli/callback")
	if !good.valid() || good.address != "127.0.0.1:38719" {
		t.Fatal("invalid callback address")
	}
	for _, bad := range []string{
		strings.Replace(good.AuthorizationURL, "https:", "http:", 1),
		strings.Replace(good.AuthorizationURL, "id.example", "other@id.example", 1),
		strings.Replace(good.AuthorizationURL, good.State, oauth2.GenerateVerifier(), 1),
		strings.Replace(good.AuthorizationURL, "127.0.0.1", "example.com", 1),
		strings.Replace(good.AuthorizationURL, "S256", "plain", 1),
		strings.Replace(good.AuthorizationURL, "code_challenge=", "code_challenge=x", 1),
		good.AuthorizationURL + "&redirect_uri=https://other.test",
		good.AuthorizationURL + "&state=" + good.State,
		good.AuthorizationURL + "&key=" + good.Verifier,
	} {
		attempt := good
		attempt.AuthorizationURL = bad
		if attempt.valid() {
			t.Fatal("accepted invalid request")
		}
	}
}

func TestCLISSOCallbackBoundary(t *testing.T) {
	s := testSSOStart("http://127.0.0.1:38719/cli/callback")
	b := browserLogin{host: "127.0.0.1:38719", path: "/login/once", sso: &s, done: make(chan loginResult, 1)}
	callback := "/cli/callback?state=" + s.State
	for _, tc := range []struct {
		target string
		status int
	}{
		{b.path + "/finish", 410}, {"/cli/callback?state=wrong&code=x", 400},
		{callback + "&code=x&code=y", 400}, {callback + "&code=x&error=y", 400}, {callback + "&code=x&state=y", 400},
		{callback + "&error=private", 303}, {callback + "&code=y", 410}, {b.path + "/finish", 200}, {b.path + "/finish", 410},
	} {
		w := httptest.NewRecorder()
		b.ServeHTTP(w, httptest.NewRequest("GET", "http://"+b.host+tc.target, nil))
		if w.Code != tc.status || strings.Contains(w.Body.String(), "private") || (w.Code == 303 && w.Header().Get("Location") != b.path+"/finish") {
			t.Fatal(tc.status, w.Code)
		}
	}
	if len(b.done) != 1 || (<-b.done).err == nil {
		t.Fatal("cancellation failed")
	}
}

func TestCLISSOLifecycle(t *testing.T) {
	for _, mode := range []string{"success", "denied", "unlinked", "mismatch"} {
		t.Run(mode, func(t *testing.T) {
			testConfig(t)
			old := cliConfig{Endpoint: "https://old.example", TokenEndpoint: "https://old.example", Token: "old-secret"}
			if err := old.save(); err != nil {
				t.Fatal(err)
			}
			ln, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			callback := "http://" + ln.Addr().String() + "/cli/callback"
			attempt := testSSOStart(callback)
			ln.Close()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/validate-token" && (r.Method != "POST" || r.Header.Get("Authorization") != "") {
					t.Error("sent credentials to public endpoint")
				}
				switch r.URL.Path {
				case "/api/v1/sso/cli/start":
					json.NewEncoder(w).Encode(attempt)
				case "/api/v1/sso/cli/complete":
					var body map[string]string
					if json.NewDecoder(r.Body).Decode(&body) != nil || body["state"] != attempt.State || body["verifier"] != attempt.Verifier || body["code"] != "private-code" || mode == "denied" {
						t.Error("incorrect exchange")
					}
					if mode == "unlinked" {
						http.Error(w, "private-error", 403)
						return
					}
					io.WriteString(w, `{"id":3,"user":"operator","accessToken":"private-token"}`)
				case "/api/v1/validate-token":
					if r.Header.Get("Authorization") != "Bearer private-token" {
						t.Error("wrong validation credential")
					}
					if mode == "mismatch" {
						io.WriteString(w, `{"id":42,"user":"other"}`)
						return
					}
					io.WriteString(w, `{"id":3,"user":"operator"}`)
				default:
					t.Error("unexpected API request")
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			pr, pw := io.Pipe()
			defer pr.Close()
			done := make(chan error, 1)
			var out bytes.Buffer
			go func() {
				err := loginCommand(ctx, []string{"--api", srv.URL, "--sso", "--no-browser"}, nil, &out, pw)
				pw.Close()
				done <- err
			}()
			scanner := bufio.NewScanner(pr)
			if !scanner.Scan() || !scanner.Scan() {
				t.Fatal("no local SSO link")
			}
			link := scanner.Text()
			if !strings.HasPrefix(link, strings.TrimSuffix(callback, "/cli/callback")+"/login/") {
				t.Fatal("wrong browser link")
			}
			get := func(raw string) (string, string) {
				t.Helper()
				req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
				if err != nil {
					t.Fatal(err)
				}
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				data, err := io.ReadAll(resp.Body)
				if err != nil || resp.StatusCode != 200 || bytes.Contains(data, []byte("private-")) || bytes.Contains(data, []byte(attempt.Verifier)) {
					t.Fatal("unexpected or sensitive browser response")
				}
				return string(data), resp.Request.URL.String()
			}
			page, _ := get(link)
			if !strings.Contains(page, "Continue with SSO") || strings.Contains(page, `name="password"`) {
				t.Fatal("wrong login form")
			}
			result := "&code=private-code"
			if mode == "denied" {
				result = "&error=private-denial"
			}
			page, final := get(callback + "?state=" + attempt.State + result)
			if final != link+"/finish" || strings.Contains(final, "private-") {
				t.Fatal("code left in URL")
			}
			err = <-done
			if (err == nil) != (mode == "success") || strings.Contains(out.String(), "private-") || err != nil && strings.Contains(err.Error(), "private-") {
				t.Fatal("unexpected login result", err)
			}
			saved, err := readCLIConfig()
			if err != nil {
				t.Fatal(err)
			}
			if mode == "success" {
				if !strings.Contains(page, "Signed in") || saved.Token != "private-token" || saved.Endpoint != srv.URL || saved.TokenEndpoint != srv.URL {
					t.Fatal("session not saved")
				}
			} else if saved != old {
				t.Fatal("failed SSO changed stored session")
			}
		})
	}
}

func TestCLISSODisabled(t *testing.T) {
	testConfig(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	for _, args := range [][]string{{"--sso", "--no-browser", "--api", srv.URL}, {"--sso", "--user", "operator"}} {
		if err := loginCommand(context.Background(), args, nil, io.Discard, io.Discard); err == nil {
			t.Fatal(args)
		}
	}
}
