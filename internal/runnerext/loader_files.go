package runnerext

import (
	"encoding/json"
	"errors"

	"SuperStub/internal/services/rest"
)

// FileRequest describes one response file reference declared by a trusted
// MappingsLoaderExtension. It is accepted only during a snapshot load.
type FileRequest struct {
	Name      string
	Templated bool
	Literal   bool
}

type LoaderFiles func([]FileRequest) ([]map[string][]byte, error)

type SnapshotOptions struct {
	rest.PlaybackOptions
	LoaderFiles           LoaderFiles
	RequireLoaderMappings bool
}

func (load *pendingLoad) resolveFiles(raw []byte) ([]byte, error) {
	resolve := load.loaderFiles
	load.loaderFiles = nil // At most one batch per load, sharing the YAML budget.
	if resolve == nil || len(raw) > 20<<20 {
		return nil, errors.New("unexpected or oversized loader file request")
	}
	var refs []FileRequest
	if err := json.Unmarshal(raw, &refs); err != nil || len(refs) == 0 || len(refs) > 4096 {
		return nil, errors.New("invalid loader file references")
	}
	sets, err := resolve(refs)
	if err != nil {
		return nil, err
	}
	if len(sets) != len(refs) {
		return nil, errors.New("missing loader files")
	}
	return json.Marshal(struct {
		Sets []map[string][]byte `json:"sets"`
	}{sets})
}
