package app

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func createIdentityProject(t *testing.T, call workspaceCall, reader, slug, name string) string {
	t.Helper()
	source := catalogueAPI + "/builtin." + slug
	var summary models.TemplateSummary
	if err := json.Unmarshal([]byte(call("GET", source+"/preview", reader, "", 200)), &summary); err != nil || summary.Count == 0 {
		t.Fatal(summary, err)
	}
	raw := call("POST", source+"/projects?name="+name, reader, `{"digest":"`+summary.Digest+`"}`, 201)
	var project struct{ ID, Imported int }
	if err := json.Unmarshal([]byte(raw), &project); err != nil || project.Imported != summary.Count || project.ID < 1 {
		t.Fatal(raw, err)
	}
	id := strconv.Itoa(project.ID)
	t.Cleanup(func() { call("DELETE", "/api/v1/mock-apis/"+id, reader, "", 204) })
	return id
}

func identityRequest(t *testing.T, router http.Handler, host, method, path string, v url.Values, want int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(v.Encode()))
	if method == "POST" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if host != "" {
		req.Host = host
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != want {
		t.Fatalf("%s %s: %d, expected %d: %.300s", method, path, w.Code, want, w.Body.String())
	}
	return w
}

func checkOIDCProjects(t *testing.T, call workspaceCall, reader string, router http.Handler) {
	t.Helper()
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32))))
	first := createIdentityProject(t, call, reader, "google-sign-in", "signin-first")
	second := createIdentityProject(t, call, reader, "google-sign-in", "signin-second")
	root := "/projects/" + first
	const discovery = "/.well-known/openid-configuration"
	var metadata map[string]any
	if err := json.Unmarshal([]byte(call("GET", root+discovery, "", "", 200)), &metadata); err != nil || metadata["issuer"] != "http://localhost:9090"+root {
		t.Fatal(metadata, err)
	}
	const certs = "/oauth2/v3/certs"
	keys := call("GET", root+certs, "", "", 200)
	if keys == call("GET", "/projects/"+second+certs, "", "", 200) || keys != call("GET", root+certs, "", "", 200) || !strings.Contains(keys, "RS256") {
		t.Fatal("expected stable project-specific keys")
	}
	const auth = "/o/oauth2/v2/auth"
	form := call("GET", root+auth+"?client_id=demo&response_type=code&scope=openid+email&redirect_uri=https%3A%2F%2Fapp.example.org%2Fcallback", "", "", 200)
	m := regexp.MustCompile(`name="interaction" value="([^"]+)"`).FindStringSubmatch(form)
	if m == nil {
		t.Fatal("missing test login form")
	}
	response := identityRequest(t, router, "", "POST", root+auth, url.Values{"interaction": {m[1]}, "email": {"alex@example.org"}}, 303)
	redirect, err := url.Parse(response.Header().Get("Location"))
	if err != nil || redirect.Query().Get("code") == "" {
		t.Fatal(redirect, err)
	}
	values := url.Values{"client_id": {"demo"}, "grant_type": {"authorization_code"}, "redirect_uri": {"https://app.example.org/callback"}, "code": {redirect.Query().Get("code")}}
	identityRequest(t, router, "", "POST", "/projects/"+second+"/token", values, 400)
	token := identityRequest(t, router, "", "POST", root+"/token", values, 200)
	var data map[string]any
	if json.Unmarshal(token.Body.Bytes(), &data) != nil || data["id_token"] == nil {
		t.Fatal("missing token")
	}
	info := identityRequest(t, router, "", "POST", root+"/v1/userinfo", url.Values{"access_token": {data["access_token"].(string)}}, 200)
	if json.Unmarshal(info.Body.Bytes(), &data) != nil || data["email"] != "alex@example.org" {
		t.Fatal("profile missing")
	}
	call("PUT", "/api/v1/mock-apis/"+second, reader, `{"mockApi":{"name":"signin-second","hostname":"login-test"}}`, 200)
	hosted := identityRequest(t, router, "login-test.mock.localhost", "GET", discovery, nil, 200)
	if json.Unmarshal(hosted.Body.Bytes(), &metadata) != nil || metadata["issuer"] != "http://login-test.mock.localhost" {
		t.Fatal(hosted.Body.String())
	}
}

func checkSAMLProject(t *testing.T, call workspaceCall, reader string) {
	t.Helper()
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("y", 32))))
	id := createIdentityProject(t, call, reader, "saml-idp", "test-saml")
	base := "/projects/" + id
	if home := call("GET", base+"/", "", "", 200); !strings.Contains(home, "http://localhost:9090"+base+"/certificate.pem") {
		t.Fatal(home)
	}
	cert := call("GET", base+"/certificate.pem", "", "", 200)
	if !strings.Contains(cert, "BEGIN CERTIFICATE") || strings.Contains(cert, "PRIVATE KEY") || cert != call("GET", base+"/certificate.pem", "", "", 200) {
		t.Fatal("invalid signing certificate")
	}
	if !strings.Contains(call("GET", base+"/metadata", "", "", 200), "http://localhost:9090"+base+"/login") {
		t.Fatal("wrong SAML login URL")
	}
}
