package main

import (
	"fmt"

	"SuperStub/internal/runnerext"
)

// Build only the candidate snapshot. The worker may still reject a later
// extension, so a failed load must not change the active service's watches.
func (c playbackFileCatalog) loaderFiles(dir string, hashes bodyFileHashes, bundleBytes int) runnerext.LoaderFiles {
	remaining := bundleLimit - bundleBytes - c.size
	return func(refs []runnerext.FileRequest) ([]map[string][]byte, error) {
		sets := make([]map[string][]byte, len(refs))
		for i, ref := range refs {
			set, err := c.readSet(dir, ref.Name, ref.Templated, ref.Literal, nil, nil, hashes, &remaining)
			if err != nil {
				return nil, fmt.Errorf("loader response %d: %w", i+1, err)
			}
			sets[i] = set.Files
		}
		return sets, nil
	}
}
