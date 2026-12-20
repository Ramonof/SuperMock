package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
)

type settingsQuery struct {
	apiTarget
	Type string `json:"settingsType" jsonschema:"chaos, delayDistribution, rateLimits, state or openapi"`
}

type settingsUpdate struct {
	apiTarget
	Settings map[string]any `json:"settings" jsonschema:"Read with get_mock_api_settings first. Return the settings object including type and changed fields. OpenAPI requires the returned revision. portalSecurity can be NONE or OIDC."`
}

func (t *mcpTools) settings() {
	registerTool(t, "get_mock_api_settings", "Read one project settings group without the OpenAPI document.", readTool, t.getSettings)
	registerTool(t, "update_mock_api_settings", "Replace a settings group. Rate limits replace all named limits. OpenAPI changes use the saved document and can publish it or regenerate stubs.", changeTool, t.updateSettings)
}

var settingsRoutes = map[string]string{
	"chaos":             "/chaos",
	"delayDistribution": "/delay-distribution",
	"rateLimits":        "/rate-limits",
	"state":             "/scenarios?view=settings",
	"openapi":           "/openapi-contract",
}

func (in settingsQuery) endpoint() (string, error) {
	project, err := in.path()
	if err != nil {
		return "", err
	}
	suffix, ok := settingsRoutes[in.Type]
	if !ok {
		return "", errors.New("unsupported settings type")
	}
	return project + suffix, nil
}

func (t *mcpTools) getSettings(ctx context.Context, in settingsQuery) (any, error) {
	path, err := in.endpoint()
	if err != nil {
		return nil, err
	}
	if in.Type == "openapi" {
		settings, err := t.contractSettings(ctx, path)
		if err != nil {
			return nil, err
		}
		return settings.public(), nil
	}
	var result map[string]any
	if err := t.request(ctx, "GET", path, nil, &result); err != nil {
		return nil, err
	}
	if result == nil {
		return nil, errors.New("missing settings")
	}
	result["type"] = in.Type
	return result, nil
}

func (t *mcpTools) updateSettings(ctx context.Context, in settingsUpdate) (any, error) {
	kind, _ := in.Settings["type"].(string)
	query := settingsQuery{in.apiTarget, kind}
	path, err := query.endpoint()
	if err != nil {
		return nil, err
	}
	delete(in.Settings, "type")
	if kind == "openapi" {
		return t.updateContractSettings(ctx, path, in.Settings)
	}
	required := []string{kind}
	if kind == "chaos" {
		required = []string{"enabled", "percentage", "modes", "delay_ms", "statuses"}
	}
	for _, key := range required {
		if _, ok := in.Settings[key]; !ok {
			return nil, fmt.Errorf("missing %s setting", key)
		}
	}
	body, err := json.Marshal(in.Settings)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	if err := t.request(ctx, "PUT", path, body, &result); err != nil {
		return nil, err
	}
	if result == nil {
		return nil, errors.New("settings may have changed, re-read before retrying")
	}
	result["type"] = kind
	return result, nil
}

// Only the settings are returned to the client. The server accepts settings
// changes together with the document, guarded by its revision.
type contractEditor struct {
	Enabled        bool   `json:"enabled"`
	Revision       string `json:"revision"`
	Mode           string `json:"mode"`
	Validate       bool   `json:"validateResponses"`
	Public         bool   `json:"publicDocumentation"`
	PortalSecurity string `json:"portalSecurity"`
	Defaults       bool   `json:"generateDefaults"`
	DocumentSync   bool   `json:"generateDocument"`
	StubSync       bool   `json:"generateStubs"`
	Document       string `json:"document"`
}

func (s contractEditor) public() map[string]any {
	settings := map[string]any{"type": "openapi", "enabled": s.Enabled, "revision": s.Revision, "mode": s.Mode, "validateResponses": s.Validate, "publicDocumentation": s.Public, "generateDefaults": s.Defaults, "generateDocument": s.DocumentSync, "generateStubs": s.StubSync}
	if s.PortalSecurity != "" {
		settings["portalSecurity"] = s.PortalSecurity
	}
	return settings
}

func (t *mcpTools) contractSettings(ctx context.Context, path string) (contractEditor, error) {
	var result contractEditor
	err := t.request(ctx, "GET", path+"?view=editor", nil, &result)
	return result, err
}

func (t *mcpTools) updateContractSettings(ctx context.Context, path string, changes map[string]any) (any, error) {
	current, err := t.contractSettings(ctx, path)
	if err != nil {
		return nil, err
	}
	if !current.Enabled || current.Document == "" {
		return nil, errors.New("save an OpenAPI contract first")
	}
	revision, err := strconv.ParseInt(current.Revision, 10, 64)
	if err != nil || revision <= 0 || changes["revision"] != current.Revision {
		return nil, errors.New("read the latest OpenAPI settings and include their revision")
	}
	options := current.public()
	for key, value := range changes {
		switch key {
		case "revision":
		case "enabled":
			if value != true {
				return nil, errors.New("cannot delete a contract through settings")
			}
		case "portalSecurity":
			// Older servers ignore unknown query parameters. Never publish a portal
			// under the assumption that the server will enforce a new security mode.
			if current.PortalSecurity == "" {
				return nil, errors.New("server does not expose portal security")
			}
			if value != "NONE" && value != "OIDC" {
				return nil, errors.New("portalSecurity must be NONE or OIDC")
			}
			options[key] = value
		case "mode":
			if value != "none" && value != "soft" && value != "hard" && value != "hard-spec" {
				return nil, errors.New("invalid validation mode")
			}
			options[key] = value
		case "validateResponses", "publicDocumentation", "generateDefaults", "generateDocument", "generateStubs":
			if _, ok := value.(bool); !ok {
				return nil, fmt.Errorf("%s must be boolean", key)
			}
			options[key] = value
		default:
			return nil, errors.New("unsupported OpenAPI setting")
		}
	}
	q := url.Values{"revision": {current.Revision}, "mode": {options["mode"].(string)}, "scope": {"requests"}}
	if security, ok := options["portalSecurity"].(string); ok {
		if security != "NONE" && security != "OIDC" {
			return nil, errors.New("unsupported server portal security")
		}
		q.Set("portalSecurity", security)
	}
	if options["validateResponses"].(bool) {
		q.Set("scope", "requests-and-responses")
	}
	for _, key := range []string{"publicDocumentation", "generateDefaults", "generateDocument", "generateStubs"} {
		q.Set(key, strconv.FormatBool(options[key].(bool)))
	}
	if err := t.requestWithType(ctx, "PUT", path+"?"+q.Encode(), []byte(current.Document), "application/yaml", nil); err != nil {
		return nil, err
	}
	updated, err := t.contractSettings(ctx, path)
	if err != nil {
		return nil, errors.New("OpenAPI settings saved, reload to see the new revision")
	}
	return updated.public(), nil
}
