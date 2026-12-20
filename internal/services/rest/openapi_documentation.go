package rest

import (
	"bytes"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"html/template"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"SuperStub/internal/utils"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/gorilla/mux"
)

//go:embed openapi_documentation.html
var documentationHTML string

var documentationPage = template.Must(template.New("documentation").Funcs(template.FuncMap{
	"schemaType": documentedType,
	"example":    documentationExample,
	"required":   func(names []string, name string) bool { return slices.Contains(names, name) },
}).Parse(documentationHTML))

type documentedOperation struct {
	Path, Method string
	Operation    *openapi3.Operation
	Parameters   openapi3.Parameters
}

// The page renders an allowlist of contract fields. Do not serve the source
// document here: extensions can contain internal mappings and credentials.
func (s *Rest) ServeOpenAPIDocumentation(w http.ResponseWriter, r *http.Request, auth utils.ProjectAuthorizer) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	store, ok := s.stubProvider.(contractStore)
	if !ok || err != nil || project < 1 {
		http.NotFound(w, r)
		return
	}
	c, err := store.OpenAPIContract(r.Context(), project, 0)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !c.PublicDocumentation {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "Documentation unavailable", http.StatusServiceUnavailable)
		return
	}
	if c.PortalOIDC {
		// The document and its access policy come from the same revision.
		// Personal workspaces have no provider links in the installation directory.
		if auth == nil {
			http.NotFound(w, r)
			return
		}
		protected := utils.ProjectAccess(auth, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := utils.PrincipalFromContext(r.Context())
			if !ok || principal.OIDCLinkID <= 0 || principal.APITokenID != 0 {
				http.Error(w, "an OIDC sign-in is required", http.StatusForbidden)
				return
			}
			renderOpenAPIDocumentation(w, r, c.Document)
		}))
		utils.AuthMiddleware(protected).ServeHTTP(w, r)
		return
	}
	renderOpenAPIDocumentation(w, r, c.Document)
}

func renderOpenAPIDocumentation(w http.ResponseWriter, r *http.Request, document string) {
	loader := openapi3.NewLoader()
	loader.Context = r.Context()
	doc, err := loader.LoadFromData([]byte(document))
	if err != nil || doc.Info == nil || doc.Paths == nil {
		http.Error(w, "Documentation unavailable", http.StatusServiceUnavailable)
		return
	}
	paths := doc.Paths.Map()
	var operations []documentedOperation
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		item := paths[path]
		methods := item.Operations()
		for _, method := range slices.Sorted(maps.Keys(methods)) {
			op := methods[method]
			params := slices.Clone(op.Parameters)
			for _, p := range item.Parameters {
				if op.Parameters.GetByInAndName(p.Value.In, p.Value.Name) == nil {
					params = append(params, p)
				}
			}
			operations = append(operations, documentedOperation{path, method, op, params})
		}
	}
	var page documentationBuffer
	if err := documentationPage.Execute(&page, struct {
		Info       *openapi3.Info
		Operations []documentedOperation
	}{doc.Info, operations}); err != nil {
		http.Error(w, "Documentation unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(page.Len()))
	if r.Method != http.MethodHead {
		_, _ = w.Write(page.Bytes())
	}
}

// Repeated references can expand a small source document into a large page.
type documentationBuffer struct{ bytes.Buffer }

func (b *documentationBuffer) Write(data []byte) (int, error) {
	if len(data) > 16<<20-b.Len() {
		return 0, errors.New("documentation exceeds 16 MiB")
	}
	return b.Buffer.Write(data)
}

func documentedType(ref *openapi3.SchemaRef) string {
	if ref == nil || ref.Value == nil {
		return "any"
	}
	if ref.Ref != "" {
		return strings.TrimPrefix(ref.Ref, "#/components/schemas/")
	}
	v := ref.Value
	kind := strings.Join(v.Type.Slice(), " | ")
	if kind == "" && len(v.Properties) > 0 {
		kind = "object"
	}
	if kind == "" {
		kind = "any"
	}
	if v.Format != "" {
		kind += " (" + v.Format + ")"
	}
	return kind
}

func documentationExample(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	data, _ := json.Marshal(v)
	return string(data)
}
