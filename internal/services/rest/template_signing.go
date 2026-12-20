package rest

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/mocksign"
	"github.com/gorilla/mux"
)

type templateSignerReader interface {
	TemplateSigner(context.Context, int) (*mocksign.Signer, error)
}

type templateSignerStore interface {
	templateSignerReader
	SaveTemplateSigner(context.Context, int, mocksign.Input) error
	DeleteTemplateSigner(context.Context, int) error
}

func (s *Rest) TemplateSigningSettings(w http.ResponseWriter, r *http.Request) {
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
	project := int(id)
	store, ok := s.stubProvider.(templateSignerStore)
	if !ok {
		http.Error(w, "signing settings unavailable", 503)
		return
	}
	var signer *mocksign.Signer
	switch r.Method {
	case http.MethodGet:
		signer, err = store.TemplateSigner(r.Context(), project)
	case http.MethodDelete:
		err = store.DeleteTemplateSigner(r.Context(), project)
	case http.MethodPut:
		var body struct {
			Certificate mocksign.Input `json:"certificate"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "expected certificate settings", 400)
			return
		}
		if mux.Vars(r)["scope"] == "mock-apis" {
			// Build the public response from this write. A subsequent read could
			// race with a key rotation. Never echo private material to the client.
			input := body.Certificate
			if input.Public == "" || input.Private == "" || input.Certificate == "" || input.HMAC == "" {
				http.Error(w, "expected all four certificate fields", 400)
				return
			}
			signer, err = mocksign.New(input)
			if err != nil {
				break
			}
		}
		err = store.SaveTemplateSigner(r.Context(), project, body.Certificate)
	default:
		w.WriteHeader(405)
		return
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case errors.Is(err, mocksign.ErrSettings):
		http.Error(w, mocksign.ErrSettings.Error(), 400)
	case errors.Is(err, dbsource.ErrKey):
		http.Error(w, dbsource.ErrKey.Error(), 503)
	case err != nil:
		http.Error(w, "signing settings unavailable", 500)
	case signer != nil:
		writeJSON(w, map[string]any{"certificate": signer.Public()})
	default:
		w.WriteHeader(204)
	}
}

func (r *templateRenderer) bindSigner(ctx context.Context, project int, provider any) {
	r.signer = nil
	if store, ok := provider.(templateSignerReader); ok {
		r.signer = sync.OnceValues(func() (*mocksign.Signer, error) { return store.TemplateSigner(ctx, project) })
	}
}

func validateSigningOptions(call *templateHelperCall) error {
	for key, part := range call.options {
		switch key {
		case "format":
			if part.constant != "pem" && part.constant != "base64" {
				return errors.New("expected certificate format pem or base64")
			}
		case "algorithm":
			if part.constant != "rsa-sha256" && part.constant != "hmac-sha256" {
				return errors.New("expected rsa-sha256 or hmac-sha256")
			}
		case "encoding":
			if part.constant != "hex" && part.constant != "base64" {
				return errors.New("expected signature encoding hex or base64")
			}
		}
	}
	return nil
}

func (r *templateRenderer) signingValue(call *templateHelperCall, scope []loopItem) (string, error) {
	if r.signer == nil {
		return "", mocksign.ErrMissing
	}
	signer, err := r.signer()
	if err != nil {
		return "", mocksign.ErrMissing
	}
	if call.name == "x509Certificate" {
		format := "pem"
		if call.options["format"].constant == "base64" {
			format = "base64"
		}
		return signer.Certificate(format)
	}
	if r.signatures >= 16 {
		return "", errors.New("too many signatures in one response")
	}
	r.signatures++
	input, err := r.helperText(call, scope)
	if err != nil {
		return "", err
	}
	algorithm := "rsa-sha256"
	if call.options["algorithm"].constant == "hmac-sha256" {
		algorithm = "hmac-sha256"
	}
	signature, err := signer.Sign(algorithm, []byte(input))
	if err != nil {
		return "", err
	}
	if call.options["encoding"].constant == "hex" {
		return hex.EncodeToString(signature), nil
	}
	return base64.StdEncoding.EncodeToString(signature), nil
}
