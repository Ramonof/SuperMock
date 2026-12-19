package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"gopkg.in/yaml.v3"
)

const mappingVersionName = "stub-mappings.version.json"

var mappingTagPattern = regexp.MustCompile(`^"[0-9a-f]{64}"$`)

type mappingVersion struct {
	API       string            `json:"api"`
	Project   int               `json:"project"`
	Tag       string            `json:"etag"`
	Documents map[string]string `json:"documents,omitempty"`
}

func mappingETag(data []byte) string { return fmt.Sprintf(`"%x"`, sha256.Sum256(data)) }

func mappingVersionFile(dir, api string, project int, tag string, files []pullFile) pullFile {
	v := mappingVersion{API: api, Project: project, Tag: tag, Documents: map[string]string{}}
	for _, file := range files {
		if file.body != nil {
			v.Documents[filepath.Base(file.path)] = models.WireDocumentTag(file.body)
		}
	}
	data, _ := json.Marshal(v)
	return pullFile{filepath.Join(dir, mappingVersionName), append(data, '\n')}
}

func readSyncFile(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected regular file %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("file too large: %s", path)
	}
	return data, nil
}

func readMappingBundle(dir string, allowEmpty bool) ([]byte, error) {
	data, err := readSyncFile(filepath.Join(dir, "stub-mappings.yaml"), bundleLimit)
	if err != nil {
		return nil, err
	}
	return parseMappingBundle(data, allowEmpty)
}

func parseMappingBundle(data []byte, allowEmpty bool) ([]byte, error) {
	var err error
	if !json.Valid(data) {
		var doc any
		dec := yaml.NewDecoder(bytes.NewReader(data))
		if err := dec.Decode(&doc); err != nil {
			return nil, err
		}
		if dec.Decode(new(any)) != io.EOF {
			return nil, errors.New("expected a single mapping document")
		}
		data, err = json.Marshal(doc)
		if err != nil {
			return nil, err
		}
	}
	var bundle struct {
		Mappings []json.RawMessage `json:"mappings"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if len(data) > bundleLimit || dec.Decode(&bundle) != nil || bundle.Mappings == nil {
		return nil, errors.New("expected a mappings array within 20 MiB")
	}
	if len(bundle.Mappings) == 0 && !allowEmpty {
		return nil, errors.New("empty mappings would remove all HTTP stubs; use --allow-empty to confirm")
	}
	return data, nil
}

type mappingUpload struct {
	documents                 []pullFile
	previous                  map[string]string
	key, dir, path, tag, name string
	project                   int
	body                      []byte
}

func (c *adminClient) pushMappings(ctx context.Context, out io.Writer, config string, original []byte, profile string, m recorderManifest, keys []string, to string, overwrite, allowEmpty bool) error {
	var uploads []mappingUpload
	var edit *syncManifestEdit
	createdNames := make(map[string]bool)
	var total int
	projects := map[int]bool{}
	dirs := map[string]bool{}
	for _, key := range keys {
		svc, ok := m.Services[key]
		if !ok {
			return fmt.Errorf("unknown service %q", key)
		}
		switch strings.ToLower(svc.Type) {
		case "", "rest", "http", "graphql", "unstructured":
		default:
			return fmt.Errorf("service %q: push supports only HTTP mappings", key)
		}
		if to == "cloud:new" {
			if len(keys) != 1 {
				return errors.New("--to=cloud:new needs one service")
			}
			svc.Project = 0
		} else if to != "" {
			if len(keys) != 1 {
				return errors.New("--to needs a single service")
			}
			id, err := localProjectID(strings.TrimPrefix(to, "cloud:"))
			if err != nil {
				return err
			}
			svc.Project = id
		}
		if svc.Project < 0 || svc.Project != 0 && projects[svc.Project] {
			return fmt.Errorf("service %q needs a distinct destination project", key)
		}
		if svc.Project != 0 {
			projects[svc.Project] = true
		}
		dir, err := pullDirectory(config, key, svc.Path)
		if err != nil {
			return err
		}
		if dirs[strings.ToLower(dir)] {
			return fmt.Errorf("duplicate service directory %s", dir)
		}
		dirs[strings.ToLower(dir)] = true
		body, err := readMappingBundle(dir, allowEmpty || svc.Project == 0)
		if err != nil {
			return fmt.Errorf("service %q: %w", key, err)
		}
		docs, err := localDocuments(dir, svc.Type)
		if err != nil {
			return fmt.Errorf("service %q: %w", key, err)
		}
		total += len(body)
		for _, doc := range docs {
			total += len(doc.body)
		}
		if total > 64<<20 {
			return errors.New("push exceeds 64 MiB; select fewer services")
		}
		path := "/projects/" + strconv.Itoa(svc.Project) + "/wiremock"
		u := mappingUpload{documents: docs, key: key, dir: dir, path: path, project: svc.Project, body: body}
		if svc.Project == 0 {
			u.name = strings.TrimSpace(svc.Name)
			if svc.Name == "" {
				u.name = strings.TrimSpace(key)
			}
			if to == "cloud:new" {
				if err := c.attachDocuments(ctx, &u, false); err != nil {
					return err
				}
				_, _, err = c.pushNewProject(ctx, out, u.name, u.body)
				return err
			}
			if edit == nil {
				path, raw := config, original
				if profile != "" {
					path, raw = profilePath(config, profile), m.profileRaw
				}
				edit, err = newSyncEdit(path, raw, "")
				if err != nil {
					return err
				}
			}
			if err = edit.checkBinding(u, profile != ""); err != nil {
				return fmt.Errorf("service %q: %w", key, err)
			}
			if createdNames[u.name] {
				return fmt.Errorf("duplicate new project name %q", u.name)
			}
			createdNames[u.name] = true
		} else if !overwrite {
			data, err := readSyncFile(filepath.Join(dir, mappingVersionName), 16<<10)
			var v mappingVersion
			if err != nil || json.Unmarshal(data, &v) != nil || v.API != c.base || v.Project != svc.Project || !mappingTagPattern.MatchString(v.Tag) {
				return fmt.Errorf("service %q: pull from this destination first or explicitly use --overwrite", key)
			}
			u.previous = v.Documents
			u.tag = v.Tag
		}
		uploads = append(uploads, u)
	}
	if edit != nil {
		unlock, err := edit.lock()
		if err != nil {
			return err
		}
		defer unlock()
		if profile != "" {
			base := syncManifestEdit{path: config, original: original}
			if err = base.unchanged(); err != nil {
				return err
			}
		}
	}
	// Check every remote version before the first write. If-Match also covers
	// changes between this read and the PUT for each independent project.
	for i := range uploads {
		u := &uploads[i]
		if err := c.attachDocuments(ctx, u, overwrite); err != nil {
			return fmt.Errorf("service %q: %w", u.key, err)
		}
		if u.project == 0 {
			continue
		}
		current, err := c.download(ctx, u.path, 20<<20, false)
		if err != nil {
			return err
		}
		tag := mappingETag(current)
		if u.tag != "" && u.tag != tag {
			return fmt.Errorf("service %q: remote mappings have changed", u.key)
		}
		u.tag = tag
	}
	for _, u := range uploads {
		if u.project == 0 {
			if err := c.createAndLink(ctx, out, edit, u); err != nil {
				return fmt.Errorf("service %q: %w", u.key, err)
			}
			continue
		}
		tag, err := c.replaceMappings(ctx, u)
		if err != nil {
			return fmt.Errorf("service %q: %w", u.key, err)
		}
		fmt.Fprintf(out, "Updated HTTP mappings for %s in project %d\n", u.key, u.project)
		if to == "" {
			if !mappingTagPattern.MatchString(tag) {
				return errors.New("project updated without a saved version; pull before pushing again")
			}
			if err := mappingVersionFile(u.dir, c.base, u.project, tag, u.documents).publish(true); err != nil {
				return fmt.Errorf("project updated but could not save local version: %w", err)
			}
		}
	}
	return nil
}

func (c *adminClient) replaceMappings(ctx context.Context, u mappingUpload) (string, error) {
	r, err := http.NewRequestWithContext(ctx, "PUT", c.base+u.path, bytes.NewReader(u.body))
	if err != nil {
		return "", err
	}
	r.Header.Set("Authorization", "Bearer "+c.token)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("If-Match", u.tag)
	response, err := c.client.Do(r)
	if err != nil {
		return "", fmt.Errorf("verify project state before retrying: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode == 412 {
		return "", errors.New("remote mappings or documents changed during push")
	}
	if response.StatusCode != 204 {
		return "", fmt.Errorf("mapping replacement returned HTTP %d", response.StatusCode)
	}
	return response.Header.Get("X-SuperMock-Mappings-Version"), nil
}
