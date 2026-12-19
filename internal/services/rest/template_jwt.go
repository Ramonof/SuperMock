package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/mockjwt"
	"github.com/gorilla/mux"
)

type mockKeyProvider interface {
	MockJWTKeys(context.Context, int) (*mockjwt.Keys, error)
}

func (r *templateRenderer) bindMockKeys(ctx context.Context, project int, provider any) {
	r.mockKeys = nil
	if store, ok := provider.(mockKeyProvider); ok {
		r.mockKeys = sync.OnceValues(func() (*mockjwt.Keys, error) { return store.MockJWTKeys(ctx, project) })
	}
}

func (s *Rest) MockJWTSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	id, err := strconv.ParseInt(mux.Vars(r)["project_id"], 10, 32)
	if err != nil || id <= 0 {
		http.Error(w, "invalid project", 400)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q["includeSecret"]) > 1 || q.Has("includeSecret") && q.Get("includeSecret") != "true" && q.Get("includeSecret") != "false" {
		http.Error(w, "includeSecret must be true or false", 400)
		return
	}
	provider, ok := s.stubProvider.(mockKeyProvider)
	if !ok {
		http.Error(w, "mock token settings unavailable", 503)
		return
	}
	keys, err := provider.MockJWTKeys(r.Context(), int(id))
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "could not load mock signing keys, check project and encryption settings", 503)
		return
	}
	writeJSON(w, keys.Settings(q.Get("includeSecret") == "true"))
}

func validateJWTOptions(call *templateHelperCall) error {
	if len(call.options) > 128 {
		return errors.New("too many JWT claims")
	}
	if alg, ok := call.options["alg"]; ok && (alg.field != "constant" || alg.constant != "RS256" && alg.constant != "HS256") {
		return errors.New("jwt alg must be the literal HS256 or RS256")
	}
	if age, ok := call.options["maxAge"]; ok {
		if _, absolute := call.options["exp"]; absolute {
			return errors.New("use either exp or maxAge for jwt")
		}
		if age.field == "constant" {
			text, _ := age.constant.(string)
			_, err := models.TemplateDateOffset(text)
			return err
		}
	}
	return nil
}

func (r *templateRenderer) jwtValue(call *templateHelperCall, scope []loopItem, limit int) (any, error) {
	if r.mockKeys == nil {
		return nil, errors.New("jwt and jwks require a mock project")
	}
	if call.name == "jwks" {
		keys, err := r.mockKeys()
		if err != nil {
			return nil, errors.New("mock signing keys unavailable")
		}
		return keys.JWKS(), nil
	}
	if r.signedTokens >= 16 {
		return nil, errors.New("too many signed tokens in one response")
	}
	r.signedTokens++
	algorithm := "HS256"
	if part, ok := call.options["alg"]; ok {
		algorithm = part.constant.(string)
	}
	if r.instant.IsZero() {
		r.instant = time.Now().UTC()
	}
	now := r.instant
	claims := map[string]any{"iat": now.Unix(), "exp": now.AddDate(100, 0, 0).Unix(), "jti": r.request.id}
	remaining := 64 << 10
	for key, part := range call.options {
		if key == "alg" {
			continue
		}
		v, err := r.jwtClaim(key, part, scope)
		if err != nil {
			return nil, err
		}
		if key == "maxAge" {
			text, _ := v.(string)
			offset, err := models.TemplateDateOffset(text)
			if err != nil {
				return nil, err
			}
			claims["exp"] = offset.Apply(now).Unix()
			continue
		}
		remaining -= len(key)
		if !sampleFits(v, &remaining) {
			return nil, errors.New("JWT payload too large")
		}
		claims[key] = plainTemplateJSON(v)
	}
	if raw, err := json.Marshal(claims); err != nil || len(raw) > 64<<10 {
		return nil, errors.New("invalid or oversized JWT payload")
	}
	keys, err := r.mockKeys()
	if err != nil {
		return nil, errors.New("mock signing keys unavailable")
	}
	token, err := keys.Sign(algorithm, claims)
	if err != nil || len(token) > limit {
		return nil, errors.New("could not issue a mock token within the output limit")
	}
	return token, nil
}

func (r *templateRenderer) jwtClaim(name string, part templatePart, scope []loopItem) (any, error) {
	if part.calendar != nil && (part.calendar.name == "parseDate" || part.calendar.name == "truncateDate" || part.calendar.name == "now" && part.calendar.base.format == "") {
		instant, _, err := r.calendarTime(part.calendar, scope)
		if err != nil {
			return nil, err
		}
		return json.Number(strconv.FormatInt(instant.Unix(), 10)), nil
	}
	v, err := r.operandValue(part, scope)
	if err != nil {
		return nil, err
	}
	if group, ok := v.([]any); ok && part.collection && len(group) == 1 {
		v = group[0]
	}
	if name == "exp" || name == "iat" || name == "nbf" {
		if n, ok := v.(json.Number); ok {
			if _, err = n.Int64(); err == nil {
				return n, nil
			}
		}
		if text, ok := v.(string); ok {
			if t, err := time.Parse(time.RFC3339, text); err == nil {
				return json.Number(strconv.FormatInt(t.Unix(), 10)), nil
			}
		}
		return nil, errors.New("JWT time claims require a date or Unix timestamp")
	}
	return v, nil
}
