package rest

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"SuperStub/internal/domain/models"
	"github.com/oasdiff/yaml"
)

//go:embed apilibrary/*.yaml
var libraryFiles embed.FS

type templateLibrary struct {
	items     map[string]models.APITemplate
	summaries []models.TemplateSummary
}

var builtinTemplates = sync.OnceValues(func() (templateLibrary, error) {
	lib := templateLibrary{items: make(map[string]models.APITemplate)}
	files, err := libraryFiles.ReadDir("apilibrary")
	if err != nil {
		return lib, err
	}
	for _, file := range files {
		data, err := libraryFiles.ReadFile("apilibrary/" + file.Name())
		if err != nil {
			return lib, err
		}
		slug := models.BuiltinTemplatePrefix + strings.TrimSuffix(file.Name(), ".yaml")
		item, err := templateFromSpec(slug, strings.ReplaceAll(string(data), "\r\n", "\n"))
		if err != nil {
			return lib, fmt.Errorf("%s: %w", slug, err)
		}
		_, summary, err := item.Encode()
		if err != nil {
			return lib, err
		}
		lib.summaries = append(lib.summaries, summary)
		lib.items[slug] = item
	}
	return lib, nil
})

func templateFromSpec(slug, spec string) (models.APITemplate, error) {
	var item models.APITemplate
	var doc struct {
		Mappings json.RawMessage `json:"x-supermock-mappings"`
		Info     struct {
			Title, Description string
			Tags               []string `json:"x-tags"`
		}
	}
	raw, err := yaml.YAMLToJSON([]byte(spec))
	if err != nil {
		return item, err
	}
	if err = json.Unmarshal(raw, &doc); err != nil {
		return item, err
	}
	item.TemplateMetadata = models.TemplateMetadata{Slug: slug, Name: doc.Info.Title, Description: doc.Info.Description, Tags: doc.Info.Tags, Type: "REST"}
	item.OpenAPI = spec
	// Only bundled definitions can opt into explicit mappings. User-supplied
	// OpenAPI files still go through the regular operation/example importer.
	if doc.Mappings != nil {
		if err := json.Unmarshal(doc.Mappings, &item.Mappings); err != nil || len(item.Mappings) == 0 {
			return item, fmt.Errorf("expected non-empty x-supermock-mappings")
		}
		stubs, err := compileAPITemplate(context.Background(), &item)
		if err != nil {
			return item, err
		}
		for _, stub := range stubs {
			if len(stub.Webhooks()) > 0 || stub.Type == "proxy" {
				return item, fmt.Errorf("built-in mappings must run locally")
			}
		}
		return item, nil
	}
	// Generate only from fixed examples. Random parameters would change
	// the digest between replicas and prevent version-pinned creation.
	stubs, err := openAPIStubs(raw, 0, false)
	if err != nil {
		return item, err
	}
	for _, stub := range stubs {
		mapping, err := mappingFromStub(stub)
		if err != nil {
			return item, err
		}
		data, err := json.Marshal(mapping)
		if err != nil {
			return item, err
		}
		item.Mappings = append(item.Mappings, data)
	}
	return item, nil
}

func lookupAPITemplate(ctx context.Context, store templateStore, slug string) (models.APITemplate, error) {
	if !strings.HasPrefix(slug, models.BuiltinTemplatePrefix) {
		return store.APITemplate(ctx, slug)
	}
	lib, err := builtinTemplates()
	if err != nil {
		return models.APITemplate{}, err
	}
	item, ok := lib.items[slug]
	if !ok {
		return models.APITemplate{}, sql.ErrNoRows
	}
	return item, nil
}
