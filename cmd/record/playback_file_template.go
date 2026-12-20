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
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/services/rest"
)

type filePattern string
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

// Replace substitutions with a marker that cannot occur in a filename.
// Literal parts (including regexp metacharacters) must match exactly.
var fileSlot = regexp.MustCompile(`\{\{\{?[^{}]+\}\}\}?`)

func responsePattern(name string) (filePattern, error) {
	if len(name) > 4096 || strings.ContainsRune(name, 0) {
		return "", errors.New("invalid response file template")
	}
	pattern := fileSlot.ReplaceAllString(name, "\x00")
	if !strings.ContainsRune(pattern, 0) || !fs.ValidPath(pattern) || strings.ContainsAny(pattern, "\\:") || strings.Contains(pattern, "{{") || strings.Count(pattern, "/") >= 32 {
		return "", errors.New("invalid response file template path")
	}
	return filePattern(pattern), nil
}

func segmentMatcher(part string) (*regexp.Regexp, error) {
	if strings.ContainsRune(part, 0) {
		literals := strings.Split(part, "\x00")
		for k := range literals {
			literals[k] = regexp.QuoteMeta(literals[k])
		}
		return regexp.Compile("(?s)^" + strings.Join(literals, ".*") + "$")
	}
	return nil, nil
}

func segmentNames(root *os.Root, parent, part string, match *regexp.Regexp, remaining *int) ([]string, error) {
	candidates := []string{part}
	if match != nil {
		f, err := root.Open(filepath.FromSlash(parent))
		if err != nil {
			return nil, err
		}
		entries, err := f.ReadDir(*remaining + 1)
		f.Close()
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		*remaining -= len(entries)
		if *remaining < 0 {
			return nil, errors.New("too many entries in response directories")
		}
		candidates = nil
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") && !strings.HasPrefix(part, ".") {
				continue
			}
			if match.MatchString(name) {
				candidates = append(candidates, name)
			}
		}
	}
	return candidates, nil
}

// Scan only one level per path component. An interpolated segment cannot
// introduce a separator, and no client-controlled string reaches os.Open.
func (p filePattern) list(dir string) ([]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat("__files")
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("missing or unsafe response directory")
	}
	parents := []string{"__files"}
	remaining := 16384
	parts := strings.Split(string(p), "/")
	for i, part := range parts {
		last := i == len(parts)-1
		match, err := segmentMatcher(part)
		if err != nil {
			return nil, err
		}
		var next []string
		for _, parent := range parents {
			candidates, err := segmentNames(root, parent, part, match, &remaining)
			if err != nil {
				return nil, err
			}
			for _, name := range candidates {
				path := parent + "/" + name
				local, err := filepath.Localize(path)
				if err != nil || !utf8.ValidString(name) {
					return nil, errors.New("invalid response file path")
				}
				info, err := root.Lstat(local)
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				if err != nil || info.Mode()&os.ModeSymlink != 0 {
					return nil, errors.New("missing or unsafe response file")
				}
				if last && info.Mode().IsRegular() {
					next = append(next, strings.TrimPrefix(path, "__files/"))
				}
				if !last && info.IsDir() {
					next = append(next, path)
				}
				if len(next) > 4096 {
					return nil, errors.New("too many response file candidates")
				}
			}
		}
		parents = next
	}
	slices.Sort(parents)
	return parents, nil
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
		p, err := responsePattern(name)
		if err != nil {
			return false, err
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
