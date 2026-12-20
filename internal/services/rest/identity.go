package rest

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/mockidp"
	"SuperStub/internal/mockjwt"
)

const (
	identityType    = "identity"
	oidcTransformer = "supermock-oidc"
	samlTransformer = "supermock-saml-idp"
)

func validateIdentity(s models.RestStub) error {
	if s.Fault != "" || len(s.StateOperations()) > 0 || s.RateLimitName != nil || s.ResponseSequence != "" && s.ResponseSequence != "[]" {
		return errors.New("identity providers require a dedicated response without faults, rate limits or state operations")
	}
	if s.ResponseBody == samlTransformer && mockidp.SAMLRoute(s.Method, s.Path) {
		return nil
	}
	if s.ResponseBody == oidcTransformer && mockidp.OIDCRoute(s.Method, s.Path) {
		return nil
	}
	return errors.New("unknown identity provider or endpoint")
}

// Runner and mock subdomains serve the original path without the internal
// project prefix. In server mode prefer the operator's configured origin.
func identityIssuer(r *http.Request, project int, local bool) (string, error) {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	base := scheme + "://" + r.Host
	prefix := "/projects/" + strconv.Itoa(project)
	original, _, _ := strings.Cut(r.RequestURI, "?")
	if local {
		prefix = ""
	} else {
		if strings.HasPrefix(original, "/") && !strings.HasPrefix(original, "/projects/") {
			prefix = ""
		}
		if origin := strings.TrimSuffix(os.Getenv("SUPERMOCK_MOCK_ORIGIN"), "/"); origin != "" {
			if prefix != "" {
				base = origin
			} else if public, err := url.Parse(origin); err == nil {
				base = public.Scheme + "://" + r.Host
			}
		}
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", errors.New("invalid mock origin")
	}
	return base + prefix, nil
}

type samlKeyProvider interface {
	MockSAMLKeys(context.Context, int) (*mockidp.SAMLKeys, error)
}

func (s *Rest) serveIdentity(w http.ResponseWriter, r *http.Request, project int, stub models.RestStub) {
	store, ok := s.stubProvider.(dynamicStateStorage)
	if !ok {
		http.Error(w, "identity state unavailable", 503)
		return
	}
	playback, local := s.stubProvider.(*playbackStore)
	issuer, err := identityIssuer(r, project, local)
	if err != nil {
		http.Error(w, "invalid mock origin", 400)
		return
	}
	var provider interface {
		Handle(*http.Request, string) (mockidp.Reply, error)
	}
	if stub.ResponseBody == samlTransformer {
		provider = mockidp.SAML{Issuer: issuer, Keys: func() (*mockidp.SAMLKeys, error) {
			if local {
				return playback.samlKeys()
			}
			if source, ok := s.stubProvider.(samlKeyProvider); ok {
				return source.MockSAMLKeys(r.Context(), project)
			}
			return nil, errors.New("SAML key provider unavailable")
		}}
	} else {
		provider = mockidp.OIDC{
			Issuer: issuer,
			Keys: func() (*mockjwt.Keys, error) {
				if local {
					return playback.identityKeys()
				}
				if source, ok := s.stubProvider.(mockKeyProvider); ok {
					return source.MockJWTKeys(r.Context(), project)
				}
				return nil, errors.New("mock key provider unavailable")
			},
			Update: func(fn func(models.DynamicState) error) error {
				return store.WithDynamicState(r.Context(), project, fn)
			},
		}
	}
	reply, err := provider.Handle(r, stub.Path)
	if err != nil {
		http.Error(w, "test identity provider unavailable: check mock signing keys and project state", 503)
		return
	}
	stub.ResponseStatus = reply.Status
	s.writeHTTPResponse(w, r, stub, reply.Body, "application/json", reply.Header)
}
