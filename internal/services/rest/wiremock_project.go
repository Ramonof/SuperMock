package rest

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/responsefile"
)

const (
	wireProjectLimit = 20 << 20
	wireFileLimit    = 4096
)

func decodeWireMappings(data []byte) ([]wireMapping, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || fields == nil {
		return nil, errors.New("expected a WireMock mapping or mappings object")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if _, bulk := fields["mappings"]; bulk {
		// A GET /mappings export includes the total number of matches, even
		// when the response contains just one page. Import only supplied rows.
		var bundle struct {
			wireBundle
			Meta *struct {
				Total *int `json:"total"`
			} `json:"meta"`
		}
		if err := dec.Decode(&bundle); err != nil {
			return nil, err
		}
		if bundle.Mappings == nil {
			return nil, errors.New("mappings must be an array")
		}
		if _, hasMeta := fields["meta"]; hasMeta && (bundle.Meta == nil || bundle.Meta.Total == nil || *bundle.Meta.Total < len(bundle.Mappings)) {
			return nil, errors.New("meta.total must cover all supplied mappings")
		}
		return bundle.Mappings, nil
	}
	var mapping wireMapping
	if err := dec.Decode(&mapping); err != nil {
		return nil, err
	}
	return []wireMapping{mapping}, nil
}

func readWireImport(w http.ResponseWriter, r *http.Request) ([]wireMapping, error) {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch media {
	case "application/zip", "application/x-zip-compressed":
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, wireProjectLimit))
		if err != nil {
			return nil, err
		}
		archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		return readWireZIP(archive)
	case "multipart/form-data":
		r.Body = http.MaxBytesReader(w, r.Body, wireProjectLimit)
		reader, err := r.MultipartReader()
		if err != nil {
			return nil, err
		}
		files := map[string][]byte{}
		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			// The field name carries the relative path. Browsers can strip
			// directories from the multipart filename.
			name := part.FormName()
			if !validWirePath(name) || files[name] != nil {
				return nil, fmt.Errorf("invalid or duplicate project file %q", name)
			}
			if len(files) >= wireFileLimit {
				return nil, errors.New("too many project files")
			}
			files[name], err = io.ReadAll(part)
			if err != nil {
				return nil, err
			}
		}
		return projectMappings(files)
	default:
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 5<<20))
		if err != nil {
			return nil, err
		}
		return decodeWireMappings(data)
	}
}

func validWirePath(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.ContainsAny(name, "\\\x00")
}

func readWireZIP(archive *zip.Reader) ([]wireMapping, error) {
	if len(archive.File) > wireFileLimit {
		return nil, errors.New("too many archive entries")
	}
	files := map[string][]byte{}
	remaining := int64(wireProjectLimit)
	for _, f := range archive.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !validWirePath(f.Name) || !f.Mode().IsRegular() || files[f.Name] != nil {
			return nil, fmt.Errorf("invalid or duplicate project file %q", f.Name)
		}
		if f.UncompressedSize64 > uint64(remaining) {
			return nil, &http.MaxBytesError{Limit: wireProjectLimit}
		}
		part, err := f.Open()
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(io.LimitReader(part, remaining+1))
		part.Close()
		if err != nil {
			return nil, err
		}
		remaining -= int64(len(body))
		if remaining < 0 {
			return nil, &http.MaxBytesError{Limit: wireProjectLimit}
		}
		files[f.Name] = body
	}
	return projectMappings(files)
}

func projectMappings(files map[string][]byte) ([]wireMapping, error) {
	return resolveProjectMappings(files, nil)
}

func resolveProjectMappings(files map[string][]byte, load func(string) error) ([]wireMapping, error) {
	var names []string
	root := ""
	for name := range files {
		first, rest, _ := strings.Cut(name, "/")
		prefix := ""
		if first != "mappings" {
			if first == "__files" || first == "__MACOSX" || !strings.HasPrefix(rest, "mappings/") {
				continue
			}
			prefix = first + "/"
		}
		if !strings.HasSuffix(strings.ToLower(name), ".json") {
			continue
		}
		if len(names) != 0 && root != prefix {
			return nil, errors.New("expected a single WireMock project root")
		}
		root = prefix
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, errors.New("expected JSON mapping files in mappings/")
	}
	sort.Strings(names)
	var mappings []wireMapping
	remaining := wireProjectLimit
	for _, name := range names {
		items, err := decodeWireMappings(files[name])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		for _, item := range items {
			if res := item.Response; res != nil && res.FileName != nil {
				n, err := res.inlineFile(files, root, remaining, load)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", name, err)
				}
				remaining -= n
			}
			mappings = append(mappings, item)
		}
	}
	return mappings, nil
}

func (res *wireResponse) inlineFile(files map[string][]byte, root string, remaining int, load func(string) error) (int, error) {
	name := *res.FileName
	if !validWirePath(name) || res.Body != nil || res.Base64 != nil || res.JSON != nil {
		return 0, errors.New("expected a single bodyFileName")
	}
	disable, err := res.Parameters.disableFileTemplate()
	if err != nil {
		return 0, err
	}
	if res.Parameters != nil && res.Parameters.Files != nil {
		// Already self-contained. Do not fall back to files in the archive.
		return 0, nil
	}
	if strings.Contains(name, "{{") || res.Parameters != nil && res.Parameters.FileNames != nil || disable && slices.Contains(res.Transformers, "response-template") {
		if !slices.Contains(res.Transformers, "response-template") {
			return 0, errors.New("file template requires response-template")
		}
		if res.Parameters == nil {
			return 0, errors.New("dynamic bodyFileName requires explicit supermockFileNames")
		}
		paths := res.Parameters.FileNames
		if paths == nil && !strings.Contains(name, "{{") {
			paths = []string{name}
		}
		if err := responsefile.ValidateSelection(name, paths); err != nil {
			return 0, err
		}
		selected := make(map[string][]byte, len(paths))
		used := 0
		for _, path := range paths {
			key := root + "__files/" + path
			if load != nil {
				if err := load(key); err != nil {
					return 0, err
				}
			}
			body, ok := files[key]
			if !ok {
				return 0, fmt.Errorf("missing __files/%s", path)
			}
			used += len(path) + len(body)
			if used > remaining {
				return 0, &http.MaxBytesError{Limit: wireProjectLimit}
			}
			selected[path] = body
		}
		res.Parameters.Files = selected
		res.Parameters.FileNames = nil
		return used, nil
	}
	if res.Parameters != nil && res.Parameters.Disable != nil {
		res.Parameters.Disable = nil
		if res.Parameters.RateLimitName == "" {
			res.Parameters = nil
		}
	}
	key := root + "__files/" + name
	if load != nil {
		if err := load(key); err != nil {
			return 0, err
		}
	}
	body, ok := files[key]
	if !ok {
		return 0, fmt.Errorf("missing __files/%s", name)
	}
	if len(body) > remaining {
		return 0, &http.MaxBytesError{Limit: wireProjectLimit}
	}
	if utf8.Valid(body) && !bytes.ContainsRune(body, 0) {
		text := string(body)
		res.Body = &text
	} else {
		encoded := base64.StdEncoding.EncodeToString(body)
		res.Base64 = &encoded
	}
	res.FileName = nil
	return len(body), nil
}
