package project

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type mockHostFixture struct {
	owner int
	entry models.MockAPI
}

func (*mockHostFixture) ProjectRole(_ context.Context, user, project int) (string, error) {
	if user == 7 && project == 42 {
		return "admin", nil
	}
	return "", nil
}
func (f *mockHostFixture) CreateMockAPI(_ context.Context, input models.MockAPI, owner int) (models.MockAPI, error) {
	if input.Hostname == "taken" {
		return models.MockAPI{}, storage.ErrConflict
	}
	f.owner = owner
	input.ID = 42
	f.entry = input
	return f.entry, nil
}
func (f *mockHostFixture) MockAPI(_ context.Context, id int) (models.MockAPI, error) {
	if id != f.entry.ID {
		return models.MockAPI{}, sql.ErrNoRows
	}
	return f.entry, nil
}
func (*mockHostFixture) MockProjectID(_ context.Context, label string) (int, error) {
	switch label {
	case "shop":
		return 42, nil
	case "offline":
		return 0, errors.New("private backend detail")
	}
	return 0, sql.ErrNoRows
}
func (*mockHostFixture) AuthenticateUser(context.Context, string, string) (models.User, error) {
	return models.User{ID: 7, Username: "alice", Role: "user"}, nil
}
func (f *mockHostFixture) UserByID(ctx context.Context, id int) (models.User, error) {
	return f.AuthenticateUser(ctx, "", "")
}

func TestMockHostIsolationAndEscaping(t *testing.T) {
	management := mux.NewRouter()
	management.PathPrefix("/").HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	var observed *http.Request
	handler := func(w http.ResponseWriter, r *http.Request) {
		observed = r
		w.WriteHeader(202)
	}
	for _, domain := range []string{"https://bad", ":80", ".test", "a..b", "127.0.0.1", "bad host", strings.Repeat("a", 64)} {
		if _, err := MockRouter(management, mux.NewRouter(), &mockHostFixture{}, handler, domain, ""); err == nil {
			t.Fatal("accepted", domain)
		}
	}
	root, err := MockRouter(management, mux.NewRouter(), &mockHostFixture{}, handler, "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		host, path string
		status     int
	}{
		{"SHOP.mock.localhost.:8080", "/a%2Fb?x=1&x=2", 202},
		{"shop.mock.localhost", "/", 202},
		{"shop.mock.localhost", "/api/v1/login", 202},
		{"shop.mock.localhost", "/projects/10/orders", 202},
		{"shop.mock.localhost", "/a//b?", 202},
		{"gone.mock.localhost", "/api/v1/login", 404},
		{"nested.shop.mock.localhost", "/api/v1/login", 404},
		{"offline.mock.localhost", "/api/v1/login", 503},
		{"shop.mock.localhost.invalid", "/api/v1/login", 204},
		{"localhost:8080", "/api/v1/login", 204},
		{"[::1]:8080", "/api/v1/login", 204},
	} {
		observed = nil
		req := httptest.NewRequest("POST", tc.path, strings.NewReader("body"))
		req.Host = tc.host
		req.Header.Set("X-Forwarded-Host", "shop.mock.localhost")
		w := httptest.NewRecorder()
		root.ServeHTTP(w, req)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "private") || req.URL.RequestURI() != tc.path {
			t.Fatal(tc, w.Code, w.Body.String(), req.URL)
		}
		if tc.status == 202 && (observed == nil || observed.Host != tc.host || observed.URL.RequestURI() != "/projects/42"+tc.path) {
			t.Fatal(tc, observed)
		}
	}
}

func TestCreateAndReadMockHost(t *testing.T) {
	f := &mockHostFixture{}
	utils.ConfigureIdentityAuth("mock-host-test", f)
	t.Cleanup(func() { utils.ConfigureAuth("", "", "") })
	login := httptest.NewRecorder()
	utils.Authenticate(login, httptest.NewRequest("POST", "/", strings.NewReader(`{"user":"alice","pwd":"fixture"}`)))
	var auth utils.AuthResponse
	if err := json.Unmarshal(login.Body.Bytes(), &auth); err != nil || auth.AccessToken == "" {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	api := router.PathPrefix("/api/v1").Subrouter()
	api.Use(utils.AuthMiddleware)
	root, err := MockRouter(router, api, f, nil, "Mocks.Example.Test.", "https://api.example.test:8443/")
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string, signed bool, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/mock-apis"+path, strings.NewReader(body))
		if signed {
			r.Header.Set("Authorization", "Bearer "+auth.AccessToken)
		}
		w := httptest.NewRecorder()
		root.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	const valid = `{"mockApi":{"name":" Shop ","hostname":"ShOp"}}`
	call("POST", "", valid, false, 401)
	for _, bad := range []string{"a.b", "-a", "a-", "a:80", "a/x", "a_b", "*", " ", strings.Repeat("a", 64)} {
		call("POST", "", `{"mockApi":{"name":"Shop","hostname":"`+bad+`"}}`, true, 400)
	}
	call("POST", "", valid+"{}", true, 400)
	call("POST", "", `{"mockApi":{"name":"Shop","hostname":"taken"}}`, true, 409)
	created := call("POST", "", valid, true, 201)
	var result struct{ MockAPI mockAPIResource }
	if err := json.Unmarshal([]byte(created), &result); err != nil {
		t.Fatal(err)
	}
	details := result.MockAPI
	if !details.AdminSecurityEnabled || details.BaseURL != "https://shop.mocks.example.test:8443" || len(details.Domains) != 1 || details.Domains[0] != details.Host || len(details.DomainNames) != 1 {
		t.Fatal(details)
	}
	domain := details.DomainNames[0]
	if domain.DomainName != details.Host || domain.Subdomain != "shop" || len(domain.URLs) != 1 || domain.URLs[0].URL != details.BaseURL {
		t.Fatal(domain)
	}
	if f.owner != 7 || f.entry.Name != "Shop" || f.entry.Hostname != "shop" || !strings.Contains(created, `"host":"shop.mocks.example.test"`) {
		t.Fatal(f, created)
	}
	if read := call("GET", "/42", "", true, 200); read != created {
		t.Fatal(read)
	}
	call("GET", "/43", "", true, 403)
	call("PUT", "/42", valid, false, 401)
	call("PUT", "/43", valid, true, 403)
	for _, path := range []string{"/0", "/no", "/2147483648", "/42?replace=true"} {
		call("PUT", path, valid, true, 400)
	}
	for _, body := range []string{`{}`, valid + "{}", `{"mockApi":{}}`, `{"mockApi":{"name":"  "}}`, `{"mockApi":{"name":"a\u0000b"}}`, `{"mockApi":{"hostname":null}}`, `{"mockApi":{"hostname":"a.b"}}`, `{"mockApi":{"hostname":"good","hostname":""}}`, `{"mockApi":{"adminSecurityEnabled":false}}`, `{"mockApi":{"name":"a"},"mockApi":{"name":"b"}}`, `{"mockApi":{"name":"` + strings.Repeat("x", 65536) + `"}}`} {
		call("PUT", "/42", body, true, 400)
	}
	if read := call("GET", "/42", "", true, 200); read != created {
		t.Fatal(read)
	}
	if got := call("PUT", "/42", `{"mockApi":{"name":" New "}}`, true, 200); !strings.Contains(got, `"name":"New"`) || !strings.Contains(got, "shop.mocks.example.test") {
		t.Fatal(got)
	}
	if got := call("PUT", "/42", `{"mockApi":{"hostname":""}}`, true, 200); strings.Contains(got, "host") || f.entry.Name != "New" {
		t.Fatal(got)
	}
	call("GET", "/42", "", false, 401)
	for _, v := range []string{`null`, `false`, `"first","description":"next"`, `"` + strings.Repeat("я", 4097) + `"`} {
		call("PUT", "/42", `{"mockApi":{"description":`+v+`}}`, true, 400)
	}
	desc := strings.Repeat("я", 4096)
	call("POST", "", `{"mockApi":{"name":"Docs","description":"`+desc+`"}}`, true, 201)
	if f.entry.Description != desc {
		t.Fatal("lost description")
	}
	if plain := call("POST", "", `{"mockApi":{"name":"Simple"}}`, true, 201); strings.Contains(plain, "host") || !strings.Contains(plain, `"baseUrl":"https://api.example.test:8443/projects/42"`) {
		t.Fatal(plain)
	}
}

func (f *mockHostFixture) UpdateMockAPI(_ context.Context, actor, id int, patch models.MockAPIUpdate) (models.MockAPI, error) {
	if actor != 7 || id != 42 {
		return models.MockAPI{}, storage.ErrNotProjectAdmin
	}
	if patch.Description != nil {
		f.entry.Description = *patch.Description
	}
	if patch.Name != nil {
		f.entry.Name = *patch.Name
	}
	if patch.Hostname != nil {
		f.entry.Hostname = *patch.Hostname
	}
	return f.entry, nil
}

func TestMockAPIOrigin(t *testing.T) {
	for _, bad := range []string{"ftp://main", "https://user:pw@main", "http://mock.test/other", "http://main?", "https://main#frag", "http://main:0", "http://main:70000", "http://main:", "http://bad_host", "http://foo.mock.test", "//main", "http://", "https://main/%2f", "https://main./"} {
		if _, err := mockOrigin(bad, ".mock.test"); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, origin := range []string{"", "http://[::1]:8080", "https://main.example.test", "http://127.0.0.1:8080"} {
		parsed, err := mockOrigin(origin, ".mock.test")
		if err != nil {
			t.Fatal(origin, err)
		}
		h := mockHosts{origin: parsed}
		entry := models.MockAPI{ID: 12, Host: "orders.mock.test", Hostname: "orders"}
		resource := h.resource(entry)
		if origin == "" && (resource.BaseURL != "" || len(resource.DomainNames[0].URLs) != 0) {
			t.Fatal(resource)
		}
		if origin != "" && (h.resource(models.MockAPI{ID: 12}).BaseURL != origin+"/projects/12" || !strings.Contains(resource.BaseURL, "//orders.mock.test")) {
			t.Fatal(resource)
		}
	}
}
