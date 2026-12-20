package rest

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type wirePortalSecurity struct {
	Type string `json:"type"`
}

type wireOpenAPI struct {
	Portal   bool                `json:"portalEnabled"`
	Security *wirePortalSecurity `json:"portalSecurity"`
	Mode     string              `json:"validationMode"`
	Document bool                `json:"generateOpenApiFromStubs"`
	Stubs    bool                `json:"generateStubsFromOpenApi"`
	Defaults bool                `json:"generateDefaultStubs"`
}

func portalSecurity(oidc bool) string {
	if oidc {
		return "OIDC"
	}
	return "NONE"
}

func asWireOpenAPI(c models.OpenAPIContract) wireOpenAPI {
	mode := c.Mode
	switch mode {
	case "hard-spec":
		mode = "hard_spec_compliant"
	case "":
		mode = "none"
	}
	return wireOpenAPI{Portal: c.PublicDocumentation, Security: &wirePortalSecurity{Type: portalSecurity(c.PortalOIDC)}, Mode: mode, Document: c.GenerateDocument, Stubs: c.GenerateStubs, Defaults: c.GenerateDefaults}
}

func (s *Rest) wireOpenAPISettings(w http.ResponseWriter, r *http.Request) {
	project, _ := strconv.Atoi(mux.Vars(r)["project_id"])
	store, ok := s.stubProvider.(contractStore)
	if !ok {
		http.Error(w, "contract storage unavailable", 500)
		return
	}
	ctx := r.Context()
	var known int64
	if r.Method == http.MethodGet {
		known = -1
	}
	c, err := store.OpenAPIContract(ctx, project, known)
	if errors.Is(err, sql.ErrNoRows) {
		if r.Method != http.MethodGet {
			http.Error(w, "save an OpenAPI contract first", 409)
			return
		}
	} else if err != nil {
		http.Error(w, "cannot read OpenAPI settings", 500)
		return
	}
	if r.Method == http.MethodPut {
		var body struct {
			Settings *wireOpenAPI `json:"openapi"`
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil || body.Settings == nil {
			http.Error(w, "expected an openapi object", 400)
			return
		}
		v := body.Settings
		if v.Security != nil {
			if v.Security.Type != "NONE" && v.Security.Type != "OIDC" {
				http.Error(w, "expected portal security NONE or OIDC", 422)
				return
			}
			c.PortalOIDC = v.Security.Type == "OIDC"
		}
		switch v.Mode {
		case "":
			c.Mode = "none"
		case "soft", "hard", "none":
			c.Mode = v.Mode
		case "hard_spec_compliant":
			c.Mode = "hard-spec"
		default:
			http.Error(w, "unknown validation mode", 400)
			return
		}
		c.PublicDocumentation, c.GenerateDocument, c.GenerateStubs, c.GenerateDefaults = v.Portal, v.Document, v.Stubs, v.Defaults
		generation := models.OpenAPIStubGeneration{Enabled: &v.Stubs, GenerateDocument: &v.Document, GenerateDefaults: &v.Defaults, PublicDocumentation: &v.Portal, PortalOIDC: &c.PortalOIDC}
		if !saveProjectContract(w, ctx, store, project, c, &c.Revision, generation) {
			return
		}
	}
	writeJSON(w, map[string]wireOpenAPI{"openapi": asWireOpenAPI(c)})
}
