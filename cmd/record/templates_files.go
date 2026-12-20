package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
)

func readTemplates(dirs []string) ([]models.APITemplate, error) {
	var items []models.APITemplate
	seen := map[string]bool{}
	remaining := models.TemplateSyncLimit
	for _, dir := range dirs {
		info, err := os.Lstat(filepath.Clean(dir))
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New("expected a WireMock directory")
		}
		path := filepath.Join(dir, "wiremock.yaml")
		raw, err := readSyncFile(path, 4<<20)
		if err != nil {
			return nil, err
		}
		var manifest recorderManifest
		if err := decodeRecorderYAML(path, raw, &manifest); err != nil {
			return nil, err
		}
		if len(manifest.Services) == 0 {
			return nil, fmt.Errorf("no services in %s", path)
		}
		if len(items)+len(manifest.Services) > 500 {
			return nil, errors.New("expected at most 500 templates")
		}
		for key, svc := range manifest.Services {
			item, err := readTemplate(path, key, svc)
			if err != nil {
				return nil, fmt.Errorf("service %q: %w", key, err)
			}
			if seen[item.Slug] {
				return nil, fmt.Errorf("duplicate template slug %q", item.Slug)
			}
			seen[item.Slug] = true
			body, err := json.Marshal(item)
			if err != nil {
				return nil, err
			}
			remaining -= len(body)
			if remaining < 0 {
				return nil, errors.New("template sync exceeds 64 MiB")
			}
			items = append(items, item)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Slug < items[j].Slug })
	return items, nil
}

func readTemplate(path, key string, svc recorderService) (models.APITemplate, error) {
	item := models.APITemplate{TemplateMetadata: models.TemplateMetadata{Slug: svc.Slug, Name: svc.Name, Description: svc.Description, Tags: svc.Tags}, Mappings: []json.RawMessage{}}
	if item.Slug == "" {
		item.Slug = key
	}
	if item.Name == "" {
		item.Name = key
	}
	dir, err := pullDirectory(path, key, svc.Path)
	if err != nil {
		return item, err
	}
	switch strings.ToLower(svc.Type) {
	case "", "rest":
		item.Type = "REST"
		data, err := readSyncFile(filepath.Join(dir, "openapi.yaml"), 2<<20)
		if err != nil {
			return item, err
		}
		if len(data) == 0 || !utf8.Valid(data) {
			return item, errors.New("expected a UTF-8 OpenAPI document")
		}
		item.OpenAPI = string(data)
	case "unstructured":
		item.Type = "Unstructured"
	default:
		return item, errors.New("templates require REST or Unstructured")
	}
	data, err := readPublishedBundle(dir, true)
	if err == nil {
		var bundle struct {
			Mappings []json.RawMessage `json:"mappings"`
		}
		if err := json.Unmarshal(data, &bundle); err != nil {
			return item, err
		}
		item.Mappings = bundle.Mappings
	} else if !errors.Is(err, os.ErrNotExist) {
		return item, err
	}
	for _, logo := range []struct{ ext, media string }{
		{"png", "image/png"}, {"svg", "image/svg+xml"}, {"jpg", "image/jpeg"}, {"jpeg", "image/jpeg"}, {"gif", "image/gif"}, {"webp", "image/webp"},
	} {
		body, err := readSyncFile(filepath.Join(dir, "logo."+logo.ext), 1<<20)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return item, err
		}
		if item.Logo != nil {
			return item, errors.New("provide at most one logo file")
		}
		item.Logo = &models.TemplateLogo{ContentType: logo.media, Data: body}
	}
	return item, nil
}
