package users

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"html"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/mockidp"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
	"golang.org/x/oauth2"
)

type samlTestStore struct {
	loginMemory
	calls int
}

func (s *samlTestStore) SAMLUser(_ context.Context, issuer, name string, auto bool) (models.User, int64, error) {
	s.calls++
	if issuer != "urn:supermock:saml:https://idp.example" || name != "member@example.org" || !auto {
		return models.User{}, 0, sql.ErrNoRows
	}
	return models.User{ID: 42, Username: "local", Role: "user"}, s.link, nil
}

func TestSAMLLogin(t *testing.T) {
	const origin = "https://console.example"
	keys, err := mockidp.NewSAMLKeys()
	if err != nil {
		t.Fatal(err)
	}
	provider := mockidp.SAML{Issuer: "https://idp.example", Keys: func() (*mockidp.SAMLKeys, error) { return keys, nil }}
	metadata, err := provider.Handle(httptest.NewRequest("GET", "/metadata", nil), "/metadata")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "idp.xml")
	if err = os.WriteFile(path, metadata.Body, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SUPERMOCK_SAML_ORIGIN", origin)
	t.Setenv("SUPERMOCK_SAML_API_ORIGIN", "https://api.example")
	t.Setenv("SUPERMOCK_SAML_IDP_METADATA", path)
	t.Setenv("SUPERMOCK_SAML_AUTO_PROVISION", "true")
	store := &samlTestStore{loginMemory: loginMemory{link: 7}}
	utils.ConfigureIdentityAuth("test-secret", store)
	t.Cleanup(func() { utils.ConfigureAuth("", "", "") })
	router := mux.NewRouter()
	RegisterSSO(router, store)
	call := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s: %d %.140s", path, w.Code, w.Body.String())
		}
		return w
	}
	if !strings.Contains(call("GET", "/api/v1/sso", "", 200).Body.String(), `"saml":true`) {
		t.Fatal("not enabled")
	}
	if !strings.Contains(call("GET", samlPath+"/metadata", "", 200).Body.String(), "https://api.example"+samlPath+"/acs") {
		t.Fatal("missing ACS")
	}
	for _, variant := range []string{"request", "audience", "tamper", "valid"} {
		var started struct{ AuthorizationURL, State, Verifier string }
		if err = json.Unmarshal(call("POST", samlPath+"/start", "", 200).Body.Bytes(), &started); err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(started.AuthorizationURL)
		if err != nil || u.Host != "idp.example" || u.Query().Get("RelayState") != started.State {
			t.Fatal(err, u)
		}
		page, err := provider.Handle(httptest.NewRequest("GET", u.String(), nil), "/login")
		if err != nil {
			t.Fatal(err)
		}
		field := func(data []byte, name string) string {
			t.Helper()
			m := regexp.MustCompile(`name="` + name + `" value="([^"]*)"`).FindSubmatch(data)
			if m == nil {
				t.Fatalf("missing %s in %.180s", name, data)
			}
			return html.UnescapeString(string(m[1]))
		}
		form := url.Values{"email": {"member@example.org"}, "attributes": {`<saml:Attribute Name="role"><saml:AttributeValue>admin</saml:AttributeValue></saml:Attribute>`}}
		for _, name := range []string{"acs", "request_id", "audience", "RelayState"} {
			form.Set(name, field(page.Body, name))
		}
		if variant == "request" {
			form.Set("request_id", "another-id")
		}
		if variant == "audience" {
			form.Set("audience", "urn:other")
		}
		req := httptest.NewRequest("POST", "/send-response", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		response, err := provider.Handle(req, "/send-response")
		if err != nil {
			t.Fatal(err)
		}
		signed := field(response.Body, "SAMLResponse")
		if variant == "tamper" {
			data, _ := base64.StdEncoding.DecodeString(signed)
			signed = base64.StdEncoding.EncodeToString(bytes.ReplaceAll(data, []byte("member@example.org"), []byte("other@example.org")))
		}
		post := url.Values{"SAMLResponse": {signed}, "RelayState": {started.State}}.Encode()
		if variant != "valid" {
			call("POST", samlPath+"/acs", post, 401)
			continue
		}
		w := call("POST", samlPath+"/acs", post, 303)
		redirect, err := w.Result().Location()
		if err != nil || !strings.HasPrefix(redirect.String(), origin+"/login?") || redirect.Query().Get("state") != started.State || strings.Contains(redirect.String(), started.Verifier) {
			t.Fatal(redirect, err)
		}
		call("POST", samlPath+"/acs", post, 401)
		complete := func(verifier string, status int) *httptest.ResponseRecorder {
			data, _ := json.Marshal(map[string]string{"state": started.State, "code": redirect.Query().Get("code"), "verifier": verifier})
			return call("POST", samlPath+"/complete", string(data), status)
		}
		complete(oauth2.GenerateVerifier(), 401)
		if store.calls != 0 {
			t.Fatal("provisioned before verifying the initiating tab")
		}
		session := complete(started.Verifier, 200).Body.String()
		if !strings.Contains(session, `"role":"user"`) || !strings.Contains(session, `"accessToken"`) || len(store.logins) != 1 {
			t.Fatal("missing user session or audit")
		}
		complete(started.Verifier, 401)
		if store.calls != 1 {
			t.Fatal("grant reused")
		}
	}
}
func TestSAMLDisabledOnBadMetadata(t *testing.T) {
	t.Setenv("SUPERMOCK_SAML_IDP_METADATA", filepath.Join(t.TempDir(), "missing"))
	if registerSAML(mux.NewRouter(), &samlTestStore{}) {
		t.Fatal("missing metadata trusted")
	}
}
