package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/grpcschema"
)

type fileExchange struct {
	apiTarget
	Type string `json:"type" jsonschema:"stub_mappings, openapi_description, graphql_schema or grpc_descriptor"`
	Path string `json:"filePath" jsonschema:"Single filename in the configured --file-dir"`
}
type exchangeDir struct {
	path string
	info os.FileInfo
}

func (t *mcpTools) files(dir string) error {
	if dir == "" || t.readOnly {
		delete(t.disabled, "push")
		delete(t.disabled, "pull")
		return nil
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return errors.New("invalid file directory")
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return errors.New("file directory must exist")
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return errors.New("expected a directory for file exchange")
	}
	d := exchangeDir{root, info}
	registerTool(t, "push", "Upload a file from the configured exchange directory. Stub mappings are added. Schema uploads change the project.", changeTool, func(ctx context.Context, in fileExchange) (any, error) { return t.exchangeFile(ctx, d, in, true) })
	registerTool(t, "pull", "Download to a new file in the exchange directory. Never overwrites existing files. Returns content as text or Base64 for descriptors.", addTool, func(ctx context.Context, in fileExchange) (any, error) { return t.exchangeFile(ctx, d, in, false) })
	return nil
}

func (d exchangeDir) resolve(in fileExchange) (string, apiDocument, int64, error) {
	project, err := in.path()
	if err != nil {
		return "", apiDocument{}, 0, err
	}
	var doc apiDocument
	var extensions string
	limit := int64(documentLimit)
	switch in.Type {
	case "stub_mappings":
		doc.path = project + "/wiremock"
		extensions = ".json .yaml .yml"
		limit = bundleLimit
	case "openapi_description":
		doc = apiDocument{path: project + "/openapi-contract", contentType: "application/yaml"}
		extensions = ".json .yaml .yml"
	case "graphql_schema":
		doc = apiDocument{path: project + "/graphql-schema", contentType: "application/graphql", graphql: true}
		extensions = ".graphql .graphqls .gql"
	case "grpc_descriptor":
		doc = apiDocument{path: project + "/grpc/descriptor-set", contentType: "application/octet-stream"}
		extensions = ".dsc .pb .protoset .desc"
		limit = grpcschema.MaxBytes
	default:
		return "", doc, 0, errors.New("unsupported file type")
	}
	name := in.Path
	ext := strings.ToLower(filepath.Ext(name))
	if !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\:\x00") || strings.HasPrefix(name, ".") || !strings.Contains(" "+extensions+" ", " "+ext+" ") {
		return "", doc, 0, errors.New("expected a filename with the correct extension directly inside --file-dir")
	}
	current, err := os.Lstat(d.path)
	if err != nil || !current.IsDir() || !os.SameFile(d.info, current) {
		return "", doc, 0, errors.New("exchange directory changed")
	}
	return filepath.Join(d.path, name), doc, limit, nil
}

// Do not read a link or a replacement file swapped in after the type check.
func readExchangeFile(name string, limit int64) ([]byte, error) {
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("expected a regular file within the size limit")
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, errors.New("cannot open exchange file")
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return nil, errors.New("exchange file changed")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit {
		return nil, errors.New("empty, unreadable or oversized exchange file")
	}
	return data, nil
}

func (t *mcpTools) exchangeFile(ctx context.Context, d exchangeDir, in fileExchange, push bool) (any, error) {
	name, doc, limit, err := d.resolve(in)
	if err != nil {
		return nil, err
	}
	if !push {
		data, err := t.admin.download(ctx, doc.path, limit, true)
		if err != nil {
			return nil, err
		}
		if data == nil {
			return nil, errors.New("no document configured for this project")
		}
		result := map[string]string{"filePath": in.Path, "type": in.Type}
		if in.Type == "grpc_descriptor" {
			result["contentBase64"] = base64.StdEncoding.EncodeToString(data)
		} else {
			if !utf8.Valid(data) {
				return nil, errors.New("expected UTF-8 document")
			}
			result["content"] = string(data)
		}
		if _, _, _, err = d.resolve(in); err != nil {
			return nil, err
		}
		if err := (pullFile{path: name, body: data}).publish(false); err != nil {
			return nil, errors.New("choose a new, writable filename in --file-dir")
		}
		return result, nil
	}
	data, err := readExchangeFile(name, limit)
	if err != nil {
		return nil, err
	}
	switch in.Type {
	case "stub_mappings":
		if !json.Valid(data) {
			data, err = parseMappingBundle(data, false)
			if err != nil {
				return nil, errors.New("expected WireMock JSON or YAML mappings bundle")
			}
		}
		return t.importStubs(ctx, stubImport{apiTarget: in.apiTarget, Stubs: string(data)})
	case "grpc_descriptor":
		if _, err := grpcschema.Parse(data); err != nil {
			return nil, errors.New("invalid gRPC descriptor set")
		}
		err = t.requestWithType(ctx, "PUT", doc.path, data, doc.contentType, nil)
	default:
		if !utf8.Valid(data) {
			return nil, errors.New("expected UTF-8 document")
		}
		err = t.admin.pushDocument(ctx, doc, data, nil)
	}
	if err != nil {
		return nil, err
	}
	return map[string]string{"filePath": in.Path, "type": in.Type, "mockApiId": in.MockAPIID}, nil
}
