package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/services/rest"
)

// The variable part is restricted to one filename. The directory is chosen by
// the mapping, never by the request. Keep only matching files in the snapshot.
type filePattern struct{ directory, prefix, suffix string }
type fileWatches map[filePattern][]string
type playbackFileCatalog struct {
	java      bool
	size      int
	entries   int
	watches   fileWatches
	templates map[int]rest.PlaybackFileTemplate
}

func (w fileWatches) unchanged(dir string) bool {
	for pattern, old := range w {
		names, err := pattern.list(dir)
		if err != nil || !slices.Equal(names, old) {
			return false
		}
	}
	return true
}

func (p filePattern) list(dir string) ([]string, error) {
	folder := "__files"
	if p.directory != "" {
		if !fs.ValidPath(p.directory) || p.directory == "." || strings.ContainsAny(p.directory, "\\:\x00") || strings.Contains(p.directory, "{{") {
			return nil, errors.New("file template requires a fixed directory beneath __files")
		}
		folder += "/" + p.directory
	}
	local, err := filepath.Localize(folder)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	for path := local; path != "."; path = filepath.Dir(path) {
		info, err := root.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("missing or unsafe response directory")
		}
	}
	f, err := root.Open(local)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(16385)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(entries) > 16384 {
		return nil, errors.New("too many entries in response directory")
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(p.prefix, ".") {
			continue
		}
		if entry.IsDir() || !strings.HasPrefix(name, p.prefix) || !strings.HasSuffix(name, p.suffix) || len(name) < len(p.prefix)+len(p.suffix) {
			continue
		}
		if !utf8.ValidString(name) || entry.Type()&os.ModeSymlink != 0 {
			return nil, errors.New("unsafe response file")
		}
		if p.directory != "" {
			name = p.directory + "/" + name
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names, nil
}

// Remove just the file-specific option before passing the inline mapping
// through the regular response and rate-limit validators.
func fileTemplateOptions(res rawObject) (bool, error) {
	var params rawObject
	if raw := res["transformerParameters"]; raw != nil {
		if err := json.Unmarshal(raw, &params); err != nil {
			return false, err
		}
	}
	value, found := params["disableBodyFileTemplating"]
	if !found {
		return false, nil
	}
	var disable *bool
	if json.Unmarshal(value, &disable) != nil || disable == nil {
		return false, errors.New("disableBodyFileTemplating must be boolean")
	}
	delete(params, "disableBodyFileTemplating")
	if len(params) == 0 {
		delete(res, "transformerParameters")
	} else {
		res["transformerParameters"], _ = json.Marshal(params)
	}
	return *disable, nil
}

func (c *playbackFileCatalog) collect(dir, name string, index int, res rawObject, hashes bodyFileHashes, remaining *int) (bool, error) {
	params := res["transformerParameters"]
	disable, err := fileTemplateOptions(res)
	if c.java && params != nil {
		res["transformerParameters"] = params
	}
	if err != nil {
		return false, err
	}
	dynamic := strings.Contains(name, "{{")
	if !dynamic && !disable {
		return false, nil
	}
	var transformers []string
	if json.Unmarshal(res["transformers"], &transformers) != nil || !slices.Contains(transformers, "response-template") {
		if !dynamic {
			return false, nil
		}
		return false, errors.New("templated bodyFileName requires response-template")
	}
	names := []string{name}
	if dynamic {
		slash := strings.LastIndexByte(name, '/')
		if slash == 0 {
			return false, errors.New("absolute response file path")
		}
		leaf := name[slash+1:]
		start, end := strings.Index(leaf, "{{"), strings.LastIndex(leaf, "}}")
		if start < 0 || end < start || strings.ContainsAny(leaf, "\\:\x00") {
			return false, errors.New("invalid response filename template")
		}
		p := filePattern{prefix: leaf[:start], suffix: leaf[end+2:]}
		if slash > 0 {
			p.directory = name[:slash]
		}
		var known bool
		names, known = c.watches[p]
		if !known {
			if len(c.watches) >= 256 {
				return false, errors.New("too many response file patterns")
			}
			names, err = p.list(dir)
			if err != nil {
				return false, err
			}
			if len(names) == 0 {
				return false, errors.New("no files match bodyFileName template")
			}
			if c.watches == nil {
				c.watches = make(fileWatches)
			}
			c.watches[p] = names
		}
	}
	set := rest.PlaybackFileTemplate{Literal: disable, Files: make(map[string][]byte)}
	c.entries += len(names)
	if c.entries > 4096 {
		return false, errors.New("too many response file candidates")
	}
	for _, path := range names {
		if _, known := hashes[path]; !known && len(hashes) >= 4096 {
			return false, errors.New("too many distinct response files")
		}
		body, err := readResponseFile(dir, path, int64(*remaining))
		if err != nil {
			return false, fmt.Errorf("__files/%q: %w", path, err)
		}
		if c.java && !disable && (!utf8.Valid(body) || slices.Contains(body, byte(0))) {
			return false, fmt.Errorf("binary response file %q requires disableBodyFileTemplating", path)
		}
		c.size += len(body) + len(path)
		*remaining -= len(body) + len(path)
		if *remaining < 0 {
			return false, errors.New("expanded responses exceed 20 MiB")
		}
		hash := sha256.Sum256(body)
		if old, known := hashes[path]; known && old != hash {
			return false, errors.New("response file changed during load")
		}
		hashes[path] = hash
		set.Files[path] = body
	}
	if c.templates == nil {
		c.templates = make(map[int]rest.PlaybackFileTemplate)
	}
	c.templates[index] = set
	if c.java {
		// WireMock resolves the filename after its request filters. Isolate each
		// mapping so a name cannot select another rule's files.
		res["bodyFileName"], _ = json.Marshal(fmt.Sprintf("%d/%s", index, name))
		return true, nil
	}
	// Compile the path as a normal response template, then render the chosen
	// contents using the same request, data source and state transaction.
	res["body"] = res["bodyFileName"]
	delete(res, "bodyFileName")
	return true, nil
}
