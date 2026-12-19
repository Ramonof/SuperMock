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
	"strings"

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
	importConfigFlag(flags, &o.policy, &o.target.Rules)
	paths, err := commandOperands(flags, args)
	if err != nil {
		return err
	}
	if err = runnerDefaults(flags, "WMC_IMPORT_", "to", "import-config-file"); err != nil {
		return err
	}
	if len(paths) != 1 || paths[0] == "" || o.project == 0 {
		return errors.New("usage: import FILE_OR_DIRECTORY --to PROJECT_ID [--api URL] [--import-config-file FILE]")
	}
	admin, err := newAdminClient(o.api)
	if err != nil {
		return err
	}
	mappings, err := readImport(paths[0])
	if err != nil {
		return err
	}
	if err := mappings.Transform(o.target.Rules); err != nil {
		return err
	}
	data, media, err := mappings.Payload(o.policy != "")
	if err != nil {
		return err
	}
	endpoint, err := o.importEndpoint()
	if err != nil {
		return err
	}
	response, err := admin.postAs(ctx, endpoint, data, media)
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
	if count == nil || *count < 0 || o.policy == "" && *count != len(mappings) {
		return errors.New("unexpected project import count")
	}
	_, err = fmt.Fprintf(stdout, "%s %d\n", key, *count)
	return err
}

func readImport(path string) (rest.ImportMappings, error) {
	path = filepath.Clean(path)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		data, err := readSyncFile(path, rest.ImportLimit)
		if err != nil {
			return nil, err
		}
		return rest.ReadImportFile(data)
	}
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
	if err = dir(filepath.Join(path, "mappings")); err != nil {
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
