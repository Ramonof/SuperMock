package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/users"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type cliTestStore struct{ users.Store }

func (cliTestStore) UserProfile(_ context.Context, id int) (models.UserProfile, error) {
	return models.UserProfile{User: models.User{ID: id, Username: "operator", Role: "admin"}, EmailAddress: "operator@example.test"}, nil
}

func cliLoginServer(t *testing.T) string {
	t.Helper()
	utils.ConfigureAuth("operator", "secret with spaces ", "unit-test-signing-key-32-characters")
	t.Cleanup(func() { utils.ConfigureAuth("", "", "") })
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/login", utils.Authenticate).Methods("POST")
	router.HandleFunc("/api/v1/validate-token", utils.ValidateToken).Methods("GET")
	router.Handle("/api/v1/users/{user_id}", utils.AuthMiddleware(http.HandlerFunc(users.New(cliTestStore{}).Profile))).Methods("GET")
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server.URL
}

func TestCLILoginLifecycle(t *testing.T) {
	path := testConfig(t)
	api := cliLoginServer(t)
	var out, diag bytes.Buffer
	args := []string{"--user", "operator", "--api", api}
	login := func(secret string) error {
		return loginCommand(context.Background(), args, strings.NewReader(secret+"\r\n"), &out, &diag)
	}
	if err := login("secret with spaces "); err != nil {
		t.Fatal(err)
	}
	cfg, err := readCLIConfig()
	if err != nil || cfg.Endpoint != api || cfg.TokenEndpoint != api || cfg.Token == "" {
		t.Fatal("session not saved")
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("secret with spaces")) || strings.Contains(diag.String()+out.String(), cfg.Token) {
		t.Fatal("login printed token or retained password")
	}
	if err := login("wrong-password"); err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error()+out.String()+diag.String(), "wrong-password") {
		t.Fatal("unexpected login failure")
	}
	saved, err := readCLIConfig()
	if err != nil || saved != cfg {
		t.Fatal("failed login replaced session")
	}
	out.Reset()
	if err := runCommand([]string{"whoami", "-o", "json"}, &out, &diag); err != nil {
		t.Fatal(err)
	}
	var user cliIdentity
	if json.Unmarshal(out.Bytes(), &user) != nil || user.Username != "operator" || user.Role != "admin" || user.Email != "operator@example.test" {
		t.Fatal("profile mismatch")
	}
	if err := runCommand([]string{"logout"}, &out, &diag); err != nil {
		t.Fatal(err)
	}
	if err := runCommand([]string{"whoami"}, &out, &diag); err == nil {
		t.Fatal("session survived logout")
	}
}

func TestCLILoginRejectsUntrustedDestinationsAndResponses(t *testing.T) {
	testConfig(t)
	for _, raw := range []string{"http://example.test", "http://localhost.evil.test", "https://user:pwd@host", "http://192.0.2.5"} {
		if _, err := loginEndpoint(cliConfig{}, raw); err == nil {
			t.Fatal("accepted insecure URL")
		}
	}
	for _, mode := range []string{"redirect", "oversized", "bad-token", "different-user"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/login" {
				if mode != "different-user" || r.URL.Path != "/api/v1/validate-token" {
					t.Error("followed unexpected redirect")
				}
				io.WriteString(w, `{"id":99,"user":"other"}`)
				return
			}
			if r.Header.Get("Authorization") != "" {
				t.Error("sent previous credential at login")
			}
			switch mode {
			case "redirect":
				http.Redirect(w, r, "/other", 307)
			case "oversized":
				io.WriteString(w, strings.Repeat("x", 65537))
			case "bad-token":
				io.WriteString(w, `{"id":1,"user":"operator","accessToken":"private\nsecret"}`)
			case "different-user":
				io.WriteString(w, `{"id":1,"user":"operator","accessToken":"private"}`)
			}
		}))
		var result bytes.Buffer
		err := loginCommand(context.Background(), []string{"--user", "operator", "--api", server.URL}, strings.NewReader("private-password\n"), &result, &result)
		server.Close()
		if err == nil || strings.Contains(result.String()+err.Error(), "private") {
			t.Fatal(mode)
		}
		if cfg, err := readCLIConfig(); err != nil || cfg.Token != "" {
			t.Fatal("stored unverified credential")
		}
	}
}
