package rest

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
	"golang.org/x/crypto/bcrypt"
)

type mockAuthStore interface {
	MockAuth(context.Context, int) (models.MockAuth, error)
	SetMockAuth(context.Context, int, models.MockAuth) error
}

type mockAuthInput struct {
	Kind      string          `json:"type"`
	Username  string          `json:"username"`
	Password  string          `json:"password"`
	Header    string          `json:"header"`
	Issuer    string          `json:"issuer"`
	Audiences []string        `json:"audiences"`
	Matcher   json.RawMessage `json:"matcher"`
}

func (input mockAuthInput) basicSettings() (models.MockAuth, bool) {
	if input.Kind != "basic" || input.Header != "" || len(input.Matcher) != 0 || strings.TrimSpace(input.Username) == "" || strings.Contains(input.Username, ":") ||
		len(input.Username) > 255 || strings.IndexFunc(input.Username, unicode.IsControl) >= 0 ||
		len(input.Password) == 0 || len(input.Password) > 72 || strings.IndexFunc(input.Password, unicode.IsControl) >= 0 {
		return models.MockAuth{}, false
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	return models.MockAuth{Kind: "basic", Username: input.Username, Secret: string(hash)}, err == nil
}

func (s *Rest) ManageMockAuth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	if utils.ProjectRoleFromContext(r.Context()) != "admin" {
		http.Error(w, "project administrator required", 403)
		return
	}
	project, err := strconv.ParseInt(mux.Vars(r)["project_id"], 10, 32)
	if err != nil || project < 1 {
		http.Error(w, "invalid project", 400)
		return
	}
	store, ok := s.stubProvider.(mockAuthStore)
	if !ok {
		http.Error(w, "mock authentication unavailable", 503)
		return
	}
	var auth models.MockAuth
	switch r.Method {
	case http.MethodGet:
		auth, err = store.MockAuth(r.Context(), int(project))
	case http.MethodPut:
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		d.DisallowUnknownFields()
		var input mockAuthInput
		if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid mock authentication settings", 400)
			return
		}
		switch {
		case input.Kind == "oidc":
			auth, ok = s.oidcSettings(input)
		case input.Issuer != "" || input.Audiences != nil:
			ok = false
		case input.Kind == "header":
			auth, err = input.headerSettings(int(project))
			if err == dbsource.ErrKey {
				http.Error(w, "header authentication requires SUPERMOCK_DB_CONNECTION_KEY", 503)
				return
			}
			ok = err == nil
		default:
			auth, ok = input.basicSettings()
		}
		if !ok {
			http.Error(w, "invalid mock authentication settings", 400)
			return
		}
		err = store.SetMockAuth(r.Context(), int(project), auth)
	case http.MethodDelete:
		auth.Kind = "none"
		err = store.SetMockAuth(r.Context(), int(project), auth)
	default:
		w.WriteHeader(405)
		return
	}
	if err != nil {
		http.Error(w, "could not access mock authentication", 503)
		return
	}
	if r.Method == http.MethodDelete {
		w.WriteHeader(204)
		return
	}
	writeJSON(w, auth)
}

// All hosted HTTP mock traffic passes this check before logging, recording,
// matching and state changes. Standalone Runner stores have no hosted policy.
func (s *Rest) authorizeMock(w http.ResponseWriter, r *http.Request, project int) *http.Request {
	store, hosted := s.stubProvider.(mockAuthStore)
	if !hosted {
		return r
	}
	auth, err := store.MockAuth(r.Context(), project)
	if err == nil {
		switch auth.Kind {
		case "none":
			return r
		case "header", "oidc":
			var match bool
			if auth.Kind == "header" {
				match, err = matchesCredentialHeader(r, project, auth)
			} else {
				match, err = s.matchesOIDC(r, auth)
			}
			if err != nil {
				break
			}
			if match {
				return withoutCredential(r, auth.Header)
			}
			if auth.Kind == "oidc" {
				w.Header().Set("WWW-Authenticate", `Bearer realm="SuperMock"`)
			}
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "mock authentication required", 401)
			return nil
		case "basic":
			user, password, ok := r.BasicAuth()
			if ok && len(r.Header.Values("Authorization")) == 1 && len(password) <= 72 &&
				subtle.ConstantTimeCompare([]byte(user), []byte(auth.Username)) == 1 &&
				bcrypt.CompareHashAndPassword([]byte(auth.Secret), []byte(password)) == nil {
				return withoutCredential(r, "Authorization")
			}
			w.Header().Set("WWW-Authenticate", `Basic realm="SuperMock", charset="UTF-8"`)
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "mock authentication required", 401)
			return nil
		}
	}
	http.Error(w, "mock authentication unavailable", 503)
	return nil
}

func withoutCredential(r *http.Request, header string) *http.Request {
	clean := r.Clone(r.Context())
	clean.Header.Del(header)
	return clean
}
