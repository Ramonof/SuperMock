package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/rest"
)

func importCommand(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("import", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var o options
	flags.StringVar(&o.api, "api", "", "SuperMock server URL")
	flags.Func("to", "destination project ID or cloud:ID", func(value string) error {
		if o.project != 0 {
			return errors.New("choose one destination")
		}
		id, err := localProjectID(strings.TrimPrefix(value, "cloud:"))
		if err != nil {
			return err
		}
		o.project = id
		return nil
	})
	var opts rest.ImportFileOptions
	flags.BoolVar(&opts.GenerateParameters, "generate-parameters", false, "generate path and required query values from OpenAPI or Swagger schemas")
	flags.Func("lookup-source", "map a Mountebank lookup path to a project CSV name (PATH=NAME, repeatable)", func(value string) error {
		split := strings.LastIndexByte(value, '=')
		if split <= 0 || !models.ValidCSVSourceName(value[split+1:]) {
			return errors.New("expected --lookup-source PATH=NAME with a project CSV name")
		}
		path := value[:split]
		if opts.LookupSources == nil {
			opts.LookupSources = make(map[string]string)
		}
		if _, dup := opts.LookupSources[path]; dup {
			return errors.New("duplicate --lookup-source path")
		}
		opts.LookupSources[path] = value[split+1:]
		return nil
	})
	flags.Func("imposter", "one-based imposter number in a Mountebank JSON document", func(value string) error {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || opts.Imposter != 0 {
			return errors.New("expected a single positive imposter number")
		}
		opts.Imposter = n
		return nil
	})
	importConfigFlag(flags, &o.policy, &o.target.Rules)
	paths, err := commandOperands(flags, args)
	if err != nil {
		return err
	}
	if err = runnerDefaults(flags, "WMC_IMPORT_", "to", "import-config-file", "imposter", "generate-parameters", "lookup-source"); err != nil {
		return err
	}
	if len(paths) != 1 || paths[0] == "" || o.project == 0 {
		return errors.New("usage: import FILE_OR_DIRECTORY --to PROJECT_ID [--api URL] [--import-config-file FILE] [--imposter N] [--lookup-source PATH=NAME] [--generate-parameters]")
	}
	admin, err := newAdminClient(o.api)
	if err != nil {
		return err
	}
	batch, err := o.readImport(paths[0], opts)
	if err != nil {
		return err
	}
	response, err := admin.postAs(ctx, batch.endpoint, batch.data, batch.media)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("project import returned HTTP %d", response.StatusCode)
	}
	key := "imported"
	if o.policy != "" {
		key = "changed"
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 4097))
	var result map[string]*int
	if err != nil || len(raw) > 4096 || json.Unmarshal(raw, &result) != nil {
		return errors.New("invalid project import response")
	}
	count := result[key]
	if count == nil || *count < 0 || o.policy == "" && *count != batch.count {
		return errors.New("unexpected project import count")
	}
	_, err = fmt.Fprintf(stdout, "%s %d\n", key, *count)
	return err
}

type projectImport struct {
	endpoint, media string
	data            []byte
	count           int
}

func (o options) readImport(path string, opts rest.ImportFileOptions) (*projectImport, error) {
	path = filepath.Clean(path)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	var mappings rest.ImportMappings
	if info.IsDir() {
		if opts.GenerateParameters {
			return nil, errors.New("--generate-parameters requires an OpenAPI or Swagger file")
		}
		if opts.Imposter != 0 || len(opts.LookupSources) > 0 {
			return nil, errors.New("--imposter and --lookup-source require a Mountebank JSON file")
		}
		mappings, err = readImportDirectory(path)
	} else {
		raw, errRead := readSyncFile(path, rest.ImportLimit)
		if errRead != nil {
			return nil, errRead
		}
		data, count, errMB := opts.PrepareMountebankImport(raw, o.project)
		if errMB != nil {
			return nil, errMB
		}
		if data != nil {
			if opts.GenerateParameters {
				return nil, errors.New("--generate-parameters does not apply to Mountebank imports")
			}
			if o.policy != "" || o.target.Rules != nil {
				return nil, errors.New("--import-config-file does not apply to Mountebank imports")
			}
			return &projectImport{endpoint: fmt.Sprintf("/projects/%d/mountebank", o.project), media: "application/json", data: data, count: count}, nil
		}
		mappings, err = rest.ReadImportFileWithOptions(raw, opts)
	}
	if err != nil {
		return nil, err
	}
	if err = mappings.Transform(o.target.Rules); err != nil {
		return nil, err
	}
	data, media, err := mappings.Payload(o.policy != "")
	if err != nil {
		return nil, err
	}
	endpoint, err := o.importEndpoint()
	if err != nil {
		return nil, err
	}
	return &projectImport{endpoint: endpoint, media: media, data: data, count: len(mappings)}, nil
}

func readImportDirectory(path string) (rest.ImportMappings, error) {
	dir := func(name string) error {
		info, err := os.Lstat(name)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errors.New("expected an ordinary project directory")
		}
		return nil
	}
	if err := dir(filepath.Join(path, "mappings")); err != nil {
		return nil, err
	}
	return rest.ReadImportDirectory(os.DirFS(path), func(name string, limit int64) ([]byte, error) {
		rel, err := filepath.Localize(name)
		if err != nil {
			return nil, err
		}
		for parent := filepath.Dir(rel); parent != "."; parent = filepath.Dir(parent) {
			if err := dir(filepath.Join(path, parent)); err != nil {
				return nil, err
			}
		}
		return readSyncFile(filepath.Join(path, rel), limit)
	})
}
