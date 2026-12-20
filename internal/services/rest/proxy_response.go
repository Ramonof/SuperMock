package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/runnerproxy"
)

// An origin grant belongs to one project. It is never part of an exported
// mapping or a template, and is independent of recording and webhook grants.
type projectProxyOrigins map[int]runnerproxy.Origins

func loadProjectProxyOrigins(logger *slog.Logger) projectProxyOrigins {
	raw := strings.TrimSpace(os.Getenv("SUPERMOCK_PROXY_ORIGINS"))
	if raw == "" {
		return nil
	}
	origins, err := parseProjectProxyOrigins(raw)
	if err != nil {
		if logger == nil {
			logger = slog.Default()
		}
		logger.Error("invalid SUPERMOCK_PROXY_ORIGINS, stub proxying disabled")
		return nil
	}
	return origins
}

func parseProjectProxyOrigins(raw string) (projectProxyOrigins, error) {
	var entries map[string][]string
	if json.Unmarshal([]byte(raw), &entries) != nil || entries == nil {
		return nil, errors.New("expected project origins")
	}
	grants := projectProxyOrigins{}
	for key, items := range entries {
		id, err := strconv.Atoi(key)
		if err != nil || id < 1 || strconv.Itoa(id) != key || items == nil {
			return nil, errors.New("invalid proxy project")
		}
		var origins runnerproxy.Origins
		for _, item := range items {
			if err := origins.Add(item); err != nil {
				return nil, err
			}
		}
		grants[id] = origins
	}
	return grants, nil
}

const wireProxyRewrite = "proxied-hostname-rewrite"

type wireProxyFields struct {
	Base   *string           `json:"proxyBaseUrl,omitempty"`
	Prefix *string           `json:"proxyUrlPrefixToRemove,omitempty"`
	Add    map[string]string `json:"additionalProxyRequestHeaders,omitempty"`
	Remove []string          `json:"removeProxyRequestHeaders,omitempty"`
}

type proxyResponse struct {
	wireProxyFields
	Templated bool `json:"templated,omitempty"`
	Rewrite   bool `json:"rewriteOriginHostname,omitempty"`
}

func (res *wireResponse) applyProxy(stub *models.RestStub, metadata map[string]json.RawMessage, rewrite bool) error {
	if res.Base == nil {
		if rewrite || res.Prefix != nil || res.Add != nil || res.Remove != nil {
			return errors.New("proxy options require proxyBaseUrl")
		}
		return nil
	}
	if res.Body != nil || res.JSON != nil || res.Base64 != nil || res.FileName != nil || res.Fault != "" {
		return errors.New("proxyBaseUrl cannot be combined with a body or fault")
	}
	cfg := proxyResponse{wireProxyFields: res.wireProxyFields, Templated: stub.Type == "template", Rewrite: rewrite}
	if raw, ok := metadata["supermockRewriteOriginHostname"]; ok && (string(raw) == "null" || json.Unmarshal(raw, &cfg.Rewrite) != nil) {
		return errors.New("expected boolean supermockRewriteOriginHostname")
	}
	if rewrite && !cfg.Rewrite {
		return errors.New("proxied-hostname-rewrite conflicts with supermockRewriteOriginHostname: false")
	}
	body, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	stub.Type, stub.ResponseBody = "proxy", string(body)
	return nil
}

func parseProxyResponse(raw string) (*proxyResponse, error) {
	var cfg proxyResponse
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if !json.Valid([]byte(raw)) || dec.Decode(&cfg) != nil || cfg.Base == nil {
		return nil, errors.New("expected a proxy response object with proxyBaseUrl")
	}
	return &cfg, nil
}

func checkProxyOrigin(stub models.RestStub, origins runnerproxy.Origins) error {
	if stub.Type != "proxy" {
		return nil
	}
	cfg, err := parseProxyResponse(stub.ResponseBody)
	if err != nil {
		return err
	}
	return origins.ValidateBase(*cfg.Base, cfg.Templated)
}

func (s *Rest) validateStoredStub(stub models.RestStub) error {
	if err := validateRestStub(stub); err != nil {
		return err
	}
	return s.checkStoredOrigins(stub.ProjectId, stub)
}

func (s *Rest) checkStoredOrigins(project int, stub models.RestStub) error {
	origins := s.proxyOrigins[project]
	if checkProxyOrigin(stub, origins) != nil {
		return errors.New("proxyBaseUrl is not allowed for this project")
	}
	steps, err := models.ParseResponseSteps(stub.ResponseSequence)
	if err != nil {
		return err
	}
	for i, step := range steps {
		if checkProxyOrigin(step.Apply(stub), origins) != nil {
			return fmt.Errorf("proxyBaseUrl is not allowed for this project at step %d", i+1)
		}
	}
	return nil
}

func (s *Rest) checkProxyPermissions(w http.ResponseWriter, project int, stubs []models.RestStub) bool {
	for i, stub := range stubs {
		if err := s.checkStoredOrigins(project, stub); err != nil {
			http.Error(w, fmt.Sprintf("mapping %d: %v", i+1, err), 400)
			return false
		}
	}
	return true
}

func (s *Rest) resolveProxy(project int, stub models.RestStub) (*proxyResponse, error) {
	if stub.Type != "proxy" {
		return nil, nil
	}
	cfg, err := parseProxyResponse(stub.ResponseBody)
	if err != nil {
		return nil, err
	}
	return cfg, s.proxyOrigins[project].ValidateBase(*cfg.Base, cfg.Templated)
}
