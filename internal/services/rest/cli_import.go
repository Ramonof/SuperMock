package rest

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/oasdiff/yaml"
)

// ImportMappings is a complete import batch. Keep the wire representation
// private so the CLI and the HTTP handlers use the same validation.
type ImportMappings []wireMapping

const ImportLimit = wireProjectLimit

type ImportFileOptions struct {
	Imposter           int
	LookupSources      map[string]string
	GenerateParameters bool
}

func ReadImportFile(data []byte) (ImportMappings, error) {
	return ReadImportFileWithOptions(data, ImportFileOptions{})
}

func ReadImportFileWithOptions(data []byte, opts ImportFileOptions) (ImportMappings, error) {
	const needsSpec = "--generate-parameters requires an OpenAPI or Swagger file"
	if len(data) > wireProjectLimit {
		return nil, errors.New("import exceeds 20 MiB")
	}
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		if opts.GenerateParameters {
			return nil, errors.New(needsSpec)
		}
		archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		return readWireZIP(archive)
	}
	isYAML := !json.Valid(data)
	if isYAML {
		var err error
		data, err = yaml.YAMLToJSON(data)
		if err != nil || len(data) > wireProjectLimit {
			return nil, errors.New("invalid or oversized YAML document")
		}
	}
	var fields map[string]json.RawMessage
	format := ""
	if json.Unmarshal(data, &fields) == nil {
		for _, key := range []string{"request", "mappings", "log", "item", "openapi", "swagger"} {
			if fields[key] == nil {
				continue
			}
			if format != "" {
				return nil, errors.New("ambiguous import format")
			}
			format = key
		}
		if isYAML && format != "openapi" && format != "swagger" {
			return nil, errors.New("YAML import requires an API specification")
		}
	}
	if opts.GenerateParameters && format != "openapi" && format != "swagger" {
		return nil, errors.New(needsSpec)
	}
	switch format {
	case "swagger":
		converted, err := convertSwagger(data)
		if err != nil {
			return nil, err
		}
		return readOpenAPIImport(converted, opts.GenerateParameters)
	case "openapi":
		return readOpenAPIImport(data, opts.GenerateParameters)
	case "log":
		return readHARImport(data)
	case "item":
		return readCollectionImport(data)
	}
	return decodeWireMappings(data)
}

// ReadImportDirectory loads only JSON mappings and their referenced bodies.
// read must reject links and limit each read to the remaining byte budget.
func ReadImportDirectory(root fs.FS, read func(string, int64) ([]byte, error)) (ImportMappings, error) {
	files := map[string][]byte{}
	remaining := int64(wireProjectLimit)
	load := func(name string) error {
		if _, ok := files[name]; ok {
			return nil
		}
		if len(files) >= wireFileLimit {
			return errors.New("too many project files")
		}
		data, err := read(name, remaining)
		if err != nil {
			return err
		}
		remaining -= int64(len(data))
		files[name] = data
		return nil
	}
	err := fs.WalkDir(root, "mappings", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return errors.New("expected regular mapping files")
		}
		if !strings.HasSuffix(strings.ToLower(name), ".json") {
			return nil
		}
		return load(name)
	})
	if err != nil {
		return nil, err
	}
	return resolveProjectMappings(files, load)
}

// Payload sends the entire batch in one operation, using the project's
// archive transport for bundles larger than the ordinary JSON endpoint.
func (items ImportMappings) Payload(allowDuplicates bool) ([]byte, string, error) {
	if len(items) == 0 {
		return nil, "", errors.New("no mappings to import")
	}
	if !allowDuplicates {
		if _, _, err := compileWireMappings(1, items); err != nil {
			return nil, "", err
		}
	} else {
		for i, m := range items {
			if _, err := m.stub(1); err != nil {
				return nil, "", fmt.Errorf("mapping %d: %w", i+1, err)
			}
		}
	}
	data, err := json.Marshal(wireBundle{Mappings: items})
	if err != nil {
		return nil, "", err
	}
	if len(data) <= 5<<20 {
		return data, "application/json", nil
	}
	if len(data) > wireProjectLimit {
		return nil, "", errors.New("expanded mappings exceed 20 MiB")
	}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	file, err := writer.Create("mappings/import.json")
	if err != nil {
		return nil, "", err
	}
	if _, err = file.Write(data); err != nil {
		return nil, "", err
	}
	if err = writer.Close(); err != nil {
		return nil, "", err
	}
	if buffer.Len() > wireProjectLimit {
		return nil, "", errors.New("compressed mappings exceed 20 MiB")
	}
	return buffer.Bytes(), "application/zip", nil
}

func readHARImport(data []byte) (ImportMappings, error) {
	var archive harArchive
	if json.Unmarshal(data, &archive) != nil || len(archive.Log.Entries) == 0 {
		return nil, errors.New("expected a HAR log with entries")
	}
	mappings := make(ImportMappings, 0, len(archive.Log.Entries))
	for i, entry := range archive.Log.Entries {
		stub, err := entry.stub(1)
		if err != nil {
			return nil, fmt.Errorf("HAR entry %d: %w", i+1, err)
		}
		m, err := mappingFromStub(stub)
		if err != nil {
			return nil, fmt.Errorf("HAR entry %d: %w", i+1, err)
		}
		mappings = append(mappings, m)
	}
	return mappings, nil
}

func readOpenAPIImport(data []byte, generate bool) (ImportMappings, error) {
	stubs, err := openAPIStubs(data, 1, generate)
	if err != nil {
		return nil, err
	}
	mappings := make(ImportMappings, 0, len(stubs))
	for _, stub := range stubs {
		m, err := mappingFromStub(stub)
		if err != nil {
			return nil, err
		}
		mappings = append(mappings, m)
	}
	return mappings, nil
}

// PrepareMountebankImport returns a nil payload for other import formats.
// Only send the selected imposter, without captured requests or match history.
func PrepareMountebankImport(data []byte, project, index int) ([]byte, int, error) {
	return ImportFileOptions{Imposter: index}.PrepareMountebankImport(data, project)
}

func (opts ImportFileOptions) PrepareMountebankImport(data []byte, project int) ([]byte, int, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || (fields["imposters"] == nil && (fields["protocol"] == nil || fields["stubs"] == nil)) {
		if opts.Imposter != 0 || len(opts.LookupSources) > 0 {
			return nil, 0, errors.New("--imposter and --lookup-source require a Mountebank JSON document")
		}
		return nil, 0, nil
	}
	if len(data) > mbImportLimit {
		return nil, 0, errors.New("Mountebank import exceeds 5 MiB")
	}
	for _, k := range []string{"request", "mappings", "log", "item", "openapi", "swagger"} {
		if fields[k] != nil {
			return nil, 0, errors.New("ambiguous import format")
		}
	}
	imp, err := parseMB(data, opts.Imposter)
	if err != nil {
		return nil, 0, err
	}
	if err := imp.mapLookupSources(opts.LookupSources); err != nil {
		return nil, 0, err
	}
	stubs, err := imp.convert(project)
	if err != nil {
		return nil, 0, err
	}
	imp.Requests, imp.Links, imp.NumberOfRequests = nil, nil, 0
	for i := range imp.Stubs {
		imp.Stubs[i].Matches, imp.Stubs[i].Links = nil, nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err = enc.Encode(imp); err != nil {
		return nil, 0, err
	}
	if buf.Len() > mbImportLimit {
		return nil, 0, errors.New("selected imposter exceeds 5 MiB")
	}
	return buf.Bytes(), len(stubs), nil
}
