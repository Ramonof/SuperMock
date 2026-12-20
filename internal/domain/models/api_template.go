package models

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// BuiltinTemplatePrefix uses a dot outside the workspace slug alphabet.
// A workspace sync cannot shadow a published built-in template.
const BuiltinTemplatePrefix = "builtin."

var templateSlug = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

// ValidTemplateSlug accepts identifiers from both read-only and workspace catalogues.
func ValidTemplateSlug(slug string) bool {
	return templateSlug.MatchString(strings.TrimPrefix(slug, BuiltinTemplatePrefix))
}

type TemplateMetadata struct {
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
}

type TemplateLogo struct {
	ContentType string `json:"contentType"`
	Data        []byte `json:"data"`
}

type APITemplate struct {
	TemplateMetadata
	Logo     *TemplateLogo     `json:"logo,omitempty"`
	OpenAPI  string            `json:"openapi,omitempty"`
	Mappings []json.RawMessage `json:"mappings"`
}

type TemplateSummary struct {
	TemplateMetadata
	Digest  string `json:"digest"`
	Count   int    `json:"count"`
	HasLogo bool   `json:"hasLogo"`
}

func (t APITemplate) Encode() ([]byte, TemplateSummary, error) {
	data, err := json.Marshal(t)
	if err != nil {
		return nil, TemplateSummary{}, err
	}
	return data, TemplateSummary{TemplateMetadata: t.TemplateMetadata, Digest: fmt.Sprintf("%x", sha256.Sum256(data)), Count: len(t.Mappings), HasLogo: t.Logo != nil}, nil
}

type TemplateCatalogue struct {
	Templates []TemplateSummary `json:"templates"`
	Revision  string            `json:"revision"`
}

// A snapshot covers the entire ordered catalogue, including remote-only
// templates. Confirming a prune must never delete a concurrent addition.
func CatalogueSnapshot(ordered []TemplateSummary) TemplateCatalogue {
	h := sha256.New()
	for _, item := range ordered {
		fmt.Fprintf(h, "%s\x00%s\n", item.Slug, item.Digest)
	}
	return TemplateCatalogue{Templates: ordered, Revision: fmt.Sprintf("%x", h.Sum(nil))}
}

const TemplateSyncLimit = 64 << 20

type TemplateSync struct {
	Templates []APITemplate `json:"templates"`
	DryRun    bool          `json:"dryRun"`
	Prune     bool          `json:"prune"`
	Revision  string        `json:"revision,omitempty"`
}

type TemplateAction struct {
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	Action string `json:"action"`
}

type TemplatePlan struct {
	Revision string           `json:"revision"`
	Actions  []TemplateAction `json:"actions"`
}
