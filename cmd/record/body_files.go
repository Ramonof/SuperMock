package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type bodyFileHashes map[string][sha256.Size]byte

// Only re-read files referenced by the active snapshot. An unrelated change
// under __files must not reset scenarios or trigger a mapping reload.
func (files bodyFileHashes) unchanged(dir string) bool {
	for path, hash := range files {
		data, err := readResponseFile(dir, path, bundleLimit)
		if err != nil || sha256.Sum256(data) != hash {
			return false
		}
	}
	return true
}

func readResponseFile(dir, name string, limit int64) ([]byte, error) {
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:\x00") || strings.Contains(name, "{{") {
		return nil, errors.New("expected a static relative path beneath __files")
	}
	rel, err := filepath.Localize("__files/" + name)
	if err != nil {
		return nil, errors.New("invalid response file path")
	}
	// Check directory components before and after opening. Neither a linked
	// directory nor a replacement file may become part of the snapshot.
	type parent struct {
		path string
		info os.FileInfo
	}
	var parents []parent
	for _, part := range strings.Split(filepath.Dir(rel), string(filepath.Separator)) {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("missing or unsafe response directory")
		}
		parents = append(parents, parent{dir, info})
	}
	path := filepath.Join(dir, filepath.Base(rel))
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("missing, unsafe or oversized response file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open response file")
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return nil, errors.New("response file changed during open")
	}
	for _, p := range parents {
		check, err := os.Lstat(p.path)
		if err != nil || !os.SameFile(p.info, check) {
			return nil, errors.New("response directory changed during open")
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) != info.Size() {
		return nil, errors.New("response file changed during read")
	}
	return data, nil
}

type rawObject map[string]json.RawMessage

// Inline only the response body. Keep unknown extension fields and numeric
// values as raw JSON so a round trip cannot change parameters or identifiers.
func inlineBodyFiles(dir string, data []byte) ([]byte, bodyFileHashes, error) {
	return expandBodyFiles(dir, data, nil, &playbackFileCatalog{publish: true})
}

func inlineResponseBody(body []byte) (string, json.RawMessage) {
	key, text := "body", string(body)
	if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
		key, text = "base64Body", base64.StdEncoding.EncodeToString(body)
	}
	value, _ := json.Marshal(text)
	return key, value
}

func expandBodyFiles(dir string, data []byte, fileMappings *[]int, catalog *playbackFileCatalog) ([]byte, bodyFileHashes, error) {
	var bundle struct {
		Mappings []json.RawMessage `json:"mappings"`
	}
	if err := json.Unmarshal(data, &bundle); err != nil {
		return nil, nil, err
	}
	hashes := bodyFileHashes{}
	cache := map[string]struct {
		key   string
		value json.RawMessage
	}{}
	remaining := bundleLimit
	for index, raw := range bundle.Mappings {
		var mapping, res rawObject
		if json.Unmarshal(raw, &mapping) != nil || json.Unmarshal(mapping["response"], &res) != nil {
			continue
		}
		ref, ok := res["bodyFileName"]
		if !ok {
			continue
		}
		var name string
		if json.Unmarshal(ref, &name) != nil || name == "" || res["body"] != nil || res["base64Body"] != nil || res["jsonBody"] != nil {
			return nil, nil, fmt.Errorf("mapping %d: expected a single bodyFileName", index+1)
		}
		handled, err := catalog.collect(dir, name, index, res, hashes, &remaining)
		if err != nil {
			return nil, nil, fmt.Errorf("mapping %d: %w", index+1, err)
		}
		if handled {
			if fileMappings != nil {
				*fileMappings = append(*fileMappings, index)
			}
			mapping["response"], _ = json.Marshal(res)
			bundle.Mappings[index], _ = json.Marshal(mapping)
			continue
		}
		file, seen := cache[name]
		if !seen {
			if _, known := hashes[name]; !known && len(hashes) >= 4096 {
				return nil, nil, errors.New("too many distinct response files")
			}
			body, err := readResponseFile(dir, name, int64(remaining))
			if err != nil {
				return nil, nil, fmt.Errorf("mapping %d: __files/%q: %w", index+1, name, err)
			}
			hash := sha256.Sum256(body)
			if old, known := hashes[name]; known && old != hash {
				return nil, nil, errors.New("response file changed during load")
			}
			hashes[name] = hash
			file.key, file.value = inlineResponseBody(body)
			cache[name] = file
		}
		remaining -= len(file.value)
		if remaining < 0 {
			return nil, nil, errors.New("expanded responses exceed 20 MiB")
		}
		if fileMappings != nil {
			*fileMappings = append(*fileMappings, index)
		}
		delete(res, "bodyFileName")
		res[file.key] = file.value
		mapping["response"], _ = json.Marshal(res)
		bundle.Mappings[index], _ = json.Marshal(mapping)
	}
	if len(hashes) == 0 && catalog.entries == 0 {
		return data, nil, nil
	}
	expanded, err := json.Marshal(bundle)
	if err != nil || len(expanded) > bundleLimit || len(expanded)+catalog.size > bundleLimit {
		return nil, nil, errors.New("expanded mapping bundle exceeds 20 MiB")
	}
	return expanded, hashes, nil
}

// Publish a self-contained copy without rewriting the user's local bundle.
func readPublishedBundle(dir string, allowEmpty bool) ([]byte, error) {
	data, err := readMappingBundle(dir, allowEmpty)
	if err != nil {
		return nil, err
	}
	expanded, _, err := inlineBodyFiles(dir, data)
	return expanded, err
}
