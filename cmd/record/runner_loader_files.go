package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"SuperStub/internal/runnerext"
	"SuperStub/internal/services/rest"
)

// Build only the candidate snapshot. The worker may still reject a later
// extension, so a failed load must not change the active service's watches.
func (c playbackFileCatalog) loaderFiles(dir string, hashes bodyFileHashes, bundleBytes int) runnerext.LoaderFiles {
	remaining := bundleLimit - bundleBytes - c.size
	c.templates = make(map[int]rest.PlaybackFileTemplate)
	return func(refs []runnerext.FileRequest) ([]map[string][]byte, error) {
		sets := make([]map[string][]byte, len(refs))
		for i, ref := range refs {
			if strings.Contains(ref.Name, "{{") {
				return nil, errors.New("loader requires a static response filename")
			}
			res := rawObject{}
			if ref.Templated {
				res["transformers"] = json.RawMessage(`["response-template"]`)
			}
			if ref.Literal {
				res["transformerParameters"] = json.RawMessage(`{"disableBodyFileTemplating":true}`)
			}
			handled, err := c.collect(dir, ref.Name, i, res, hashes, &remaining)
			if err != nil {
				return nil, fmt.Errorf("loader response %d: %w", i+1, err)
			}
			if !handled {
				return nil, errors.New("invalid loader response file")
			}
			sets[i] = c.templates[i].Files
		}
		return sets, nil
	}
}
