package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
)

// Publish the version file last so it never acknowledges a document that
// has not been written yet. The first file is the original HTTP export.
func (c *adminClient) versionedHTTPFiles(dir string, project int, files []pullFile) []pullFile {
	return append(files, mappingVersionFile(dir, c.base, project, mappingETag(files[0].body), files[1:]))
}

func localDocuments(dir, kind string) ([]pullFile, error) {
	names := []string{"openapi.yaml"}
	switch strings.ToLower(kind) {
	case "unstructured":
		return nil, nil
	case "graphql":
		names = append(names, "schema.graphql")
	}
	var result []pullFile
	for _, name := range names {
		path := filepath.Join(dir, name)
		data, err := readSyncFile(path, documentLimit)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(bytes.TrimSpace(data)) == 0 || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return nil, fmt.Errorf("expected nonempty UTF-8 text in %s", name)
		}
		result = append(result, pullFile{path, data})
	}
	return result, nil
}

// Preflight every selected document before the first project write. Pin
// the actual remote bytes even with --overwrite to close the GET/PUT race.
func (c *adminClient) attachDocuments(ctx context.Context, u *mappingUpload, overwrite bool) error {
	if len(u.documents) == 0 {
		return nil
	}
	var docs models.WireDocuments
	for _, file := range u.documents {
		name := filepath.Base(file.path)
		endpoint := "/openapi-contract"
		target := &docs.OpenAPI
		if name == "schema.graphql" {
			endpoint = "/graphql-schema"
			target = &docs.GraphQL
		}
		doc := &models.WireDocument{Data: file.body}
		if u.project != 0 {
			remote, err := c.download(ctx, "/projects/"+strconv.Itoa(u.project)+endpoint, documentLimit, true)
			if err != nil {
				return err
			}
			doc.IfMatch = models.WireDocumentTag(remote)
			if !overwrite && u.previous[name] != doc.IfMatch {
				return fmt.Errorf("remote %s has changed or was not pulled; pull again or use --overwrite", name)
			}
		}
		*target = doc
	}
	var bundle struct {
		Mappings  json.RawMessage      `json:"mappings"`
		Documents models.WireDocuments `json:"documents"`
	}
	if err := json.Unmarshal(u.body, &bundle); err != nil {
		return err
	}
	bundle.Documents = docs
	data, err := json.Marshal(bundle)
	if err != nil {
		return err
	}
	if len(data) > bundleLimit {
		return errors.New("encoded mappings and documents exceed 20 MiB")
	}
	u.body = data
	return nil
}
