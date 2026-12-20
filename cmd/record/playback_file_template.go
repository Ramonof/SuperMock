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

	"SuperStub/internal/responsefile"
	"SuperStub/internal/services/rest"
)

type filePattern string
type fileWatches map[filePattern][]string
type playbackFileCatalog struct {
	java      bool
	publish   bool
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

func responsePattern(name string) (filePattern, error) {
	p, err := responsefile.Parse(name)
	if err != nil || !strings.ContainsRune(string(p), 0) {
		return "", errors.New("invalid response file template path")
	}
	return filePattern(p), nil
}

func segmentNames(root *os.Root, parent string, part responsefile.Segment, remaining *int) ([]string, error) {
	literal, static := part.Literal()
	candidates := []string{literal}
	if !static {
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
			if part.Matches(name) {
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
	parts, err := responsefile.Pattern(p).Compile()
	if err != nil {
		return nil, err
	}
	for i, part := range parts {
		last := i == len(parts)-1
		var next []string
		for _, parent := range parents {
			candidates, err := segmentNames(root, parent, part, &remaining)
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

func (c *playbackFileCatalog) discover(dir, name string) ([]string, error) {
	p, err := responsePattern(name)
	if err != nil {
		return nil, err
	}
	names, known := c.watches[p]
	if !known {
		if len(c.watches) >= 256 {
			return nil, errors.New("too many response file patterns")
		}
		names, err = p.list(dir)
		if err != nil {
			return nil, err
		}
		if len(names) == 0 {
			return nil, errors.New("no files match bodyFileName template")
		}
		if c.watches == nil {
			c.watches = make(fileWatches)
		}
		c.watches[p] = names
	}

	return names, nil
}

// readSet validates and captures exactly the files a YAML or loader rule
// can use. Only YAML rules can supply a selection or a published bundle.
func (c *playbackFileCatalog) readSet(dir, name string, templated, disable bool, listed, embedded json.RawMessage, hashes bodyFileHashes, remaining *int) (rest.PlaybackFileTemplate, error) {
	dynamic := strings.Contains(name, "{{")
	if dynamic && !templated {
		return rest.PlaybackFileTemplate{}, errors.New("templated bodyFileName requires response-template")
	}
	set := rest.PlaybackFileTemplate{Literal: disable}
	if embedded != nil {
		// Pulled mappings are self-contained. Never fill in missing entries from disk.
		if err := json.Unmarshal(embedded, &set.Files); err != nil {
			return set, err
		}
		if err := set.CheckPaths(name); err != nil {
			return set, err
		}
		c.entries += len(set.Files)
	} else {
		names := []string{name}
		switch {
		case listed != nil:
			if err := json.Unmarshal(listed, &names); err != nil {
				return set, err
			}
			if err := responsefile.ValidateSelection(name, names); err != nil {
				return set, err
			}
		case dynamic && c.publish:
			return set, errors.New("publishing a templated bodyFileName requires supermockFileNames")
		case dynamic:
			var err error
			names, err = c.discover(dir, name)
			if err != nil {
				return set, err
			}
		}
		c.entries += len(names)
		if c.entries > 4096 {
			return set, errors.New("too many response file candidates")
		}
		set.Files = make(map[string][]byte, len(names))
		for _, path := range names {
			if _, known := hashes[path]; !known && len(hashes) >= 4096 {
				return set, errors.New("too many distinct response files")
			}
			body, err := readResponseFile(dir, path, int64(*remaining))
			if err != nil {
				return set, fmt.Errorf("__files/%q: %w", path, err)
			}
			*remaining -= len(body) + len(path)
			if *remaining < 0 {
				return set, errors.New("expanded responses exceed 20 MiB")
			}
			hash := sha256.Sum256(body)
			if old, known := hashes[path]; known && old != hash {
				return set, errors.New("response file changed during load")
			}
			hashes[path] = hash
			set.Files[path] = body
		}
	}
	if c.entries > 4096 {
		return set, errors.New("too many response file candidates")
	}
	for path, body := range set.Files {
		if (c.java || c.publish) && templated && !disable && (!utf8.Valid(body) || slices.Contains(body, byte(0))) {
			return set, fmt.Errorf("binary response file %q requires disableBodyFileTemplating", path)
		}
		if !c.publish {
			c.size += len(body) + len(path)
		}
	}
	return set, nil
}

func (c *playbackFileCatalog) collect(dir, name string, index int, res rawObject, hashes bodyFileHashes, remaining *int) (bool, error) {
	params := rawObject{}
	if raw := res["transformerParameters"]; raw != nil {
		if err := json.Unmarshal(raw, &params); err != nil {
			return false, err
		}
	}
	var disable bool
	if raw := params["disableBodyFileTemplating"]; raw != nil {
		var flag *bool
		if json.Unmarshal(raw, &flag) != nil || flag == nil {
			return false, errors.New("disableBodyFileTemplating must be boolean")
		}
		disable = *flag
	}
	listed, embedded := params["supermockFileNames"], params["supermockBodyFiles"]
	if listed != nil && embedded != nil {
		return false, errors.New("cannot combine local and embedded response files")
	}
	delete(params, "supermockBodyFiles")
	delete(params, "supermockFileNames")
	if !c.java {
		delete(params, "disableBodyFileTemplating")
	}
	defer func() {
		if len(params) == 0 {
			delete(res, "transformerParameters")
		} else {
			res["transformerParameters"], _ = json.Marshal(params)
		}
	}()
	dynamic := strings.Contains(name, "{{")
	static := !dynamic && listed == nil && embedded == nil
	if static && !disable && !c.java {
		return false, nil
	}
	var transformers []string
	templated := json.Unmarshal(res["transformers"], &transformers) == nil && slices.Contains(transformers, "response-template")
	if !templated {
		if embedded != nil && responsefile.RecordingKey(name) != "" {
			// Download-only recordings carry a single literal file. Never read a
			// local fallback or interpret request expressions in the payload.
			var files map[string][]byte
			if len(transformers) != 0 || disable || json.Unmarshal(embedded, &files) != nil || len(files) != 1 || files[name] == nil {
				return false, errors.New("expected one static recorded response file")
			}
			c.entries++
			if c.entries > 4096 {
				return false, errors.New("too many response file candidates")
			}
			key, value := inlineResponseBody(files[name])
			*remaining -= len(value)
			if *remaining < 0 {
				return false, errors.New("expanded responses exceed 20 MiB")
			}
			delete(res, "bodyFileName")
			res[key] = value
			return true, nil
		}
		if !static {
			return false, errors.New("templated bodyFileName requires response-template")
		}
		if !c.java {
			return false, nil
		}
	}
	set, err := c.readSet(dir, name, templated, disable, listed, embedded, hashes, remaining)
	if err != nil {
		return false, err
	}
	if c.publish {
		if disable {
			params["disableBodyFileTemplating"] = json.RawMessage("true")
		}
		params["supermockBodyFiles"], _ = json.Marshal(set.Files)
		return true, nil
	}
	if c.templates == nil {
		c.templates = make(map[int]rest.PlaybackFileTemplate)
	}
	c.templates[index] = set
	if c.java {
		// Preserve ordinary names for Java transformers. A colon is never
		// legal in a static path, so even a file named "0/page" cannot be
		// selected by mapping zero's dynamic filename.
		if !static {
			res["bodyFileName"], _ = json.Marshal(fmt.Sprintf(":%d/%s", index, name))
		}
		return true, nil
	}
	// Compile the path as a normal response template, then render the chosen
	// contents using the same request, data source and state transaction.
	res["body"] = res["bodyFileName"]
	delete(res, "bodyFileName")
	return true, nil
}
