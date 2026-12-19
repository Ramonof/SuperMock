package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type collectionRequest struct {
	Method string
	URL    json.RawMessage
	Header json.RawMessage
	Body   json.RawMessage
}
type collectionHeader struct {
	Key, Value string
	Disabled   bool
}
type collectionExample struct {
	Code            int
	Body            string
	Header          []collectionHeader
	OriginalRequest *collectionRequest
}
type collectionItem struct {
	Name     string
	Item     []collectionItem
	Request  json.RawMessage
	Response []collectionExample
}

func collectionPath(raw json.RawMessage) (string, error) {
	var path string
	if json.Unmarshal(raw, &path) == nil {
		return "/" + strings.TrimLeft(path, "/"), nil
	}
	var parts []json.RawMessage
	if err := json.Unmarshal(raw, &parts); err != nil {
		return "", errors.New("invalid URL path")
	}
	segments := make([]string, 0, len(parts))
	for _, part := range parts {
		var value string
		if err := json.Unmarshal(part, &value); err != nil {
			var segment struct{ Value *string }
			if json.Unmarshal(part, &segment) != nil || segment.Value == nil {
				return "", errors.New("invalid URL segment")
			}
			value = *segment.Value
		}
		segments = append(segments, value)
	}
	return "/" + strings.Join(segments, "/"), nil
}

func expandCollectionURL(input string, vars map[string]string) (string, error) {
	return expandCollectionValue(input, vars, 8192)
}

func expandCollectionValue(input string, vars map[string]string, limit int) (string, error) {
	var b strings.Builder
	for {
		before, tail, found := strings.Cut(input, "{{")
		if b.Len()+len(before) > limit {
			return "", fmt.Errorf("expanded value exceeds %d bytes", limit)
		}
		b.WriteString(before)
		if !found {
			return b.String(), nil
		}
		key, rest, ok := strings.Cut(tail, "}}")
		value, known := vars[key]
		if !ok {
			return "", errors.New("invalid variable expression")
		}
		if !known {
			value = "{{" + key + "}}"
		}
		if b.Len()+len(value) > limit {
			return "", fmt.Errorf("expanded value exceeds %d bytes", limit)
		}
		b.WriteString(value)
		input = rest
	}
}

func collectionRoute(req collectionRequest, vars map[string]string) (string, string, error) {
	var raw string
	var obj struct {
		Raw   string
		Path  json.RawMessage
		Query []collectionHeader
	}
	if err := json.Unmarshal(req.URL, &raw); err != nil {
		if err = json.Unmarshal(req.URL, &obj); err != nil {
			return "", "", errors.New("invalid request URL")
		}
		raw = obj.Raw
		if raw == "" && len(obj.Path) > 0 {
			raw, err = collectionPath(obj.Path)
			if err != nil {
				return "", "", err
			}
		}
	}
	raw, err := expandCollectionURL(raw, vars)
	if err != nil {
		return "", "", err
	}
	// The host is irrelevant to project routes. Postman frequently leaves its
	// base URL in an environment variable that isn't exported with the collection.
	if strings.HasPrefix(raw, "{{") {
		if end := strings.Index(raw, "}}/"); end >= 0 && !strings.Contains(raw[:end], "/") {
			raw = raw[end+2:]
		}
	}
	if raw == "" || strings.Contains(raw, "{{") {
		return "", "", errors.New("unresolved request URL")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "" && u.Scheme != "https" && u.Scheme != "http") {
		return "", "", errors.New("invalid HTTP URL")
	}
	segments := strings.Split(u.Path, "/")
	for i, part := range segments {
		if strings.HasPrefix(part, ":") && len(part) > 1 {
			segments[i] = "{" + part[1:] + "}"
		}
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", "", err
	}
	if obj.Query != nil {
		query = url.Values{}
		for _, q := range obj.Query {
			if !q.Disabled {
				v, err := expandCollectionURL(q.Value, vars)
				if err != nil {
					return "", "", err
				}
				if strings.Contains(v, "{{") {
					return "", "", errors.New("unresolved query variable")
				}
				query.Add(q.Key, v)
			}
		}
	}
	params := map[string]string{}
	for k, v := range query {
		if len(v) != 1 {
			return "", "", errors.New("repeated query keys are unsupported")
		}
		params[k] = v[0]
	}
	encoded, _ := json.Marshal(params)
	return strings.Join(segments, "/"), string(encoded), nil
}

func collectionStubs(items []collectionItem, vars map[string]string, project int, matchRequest bool) ([]models.RestStub, error) {
	remaining := wireProjectLimit
	var stubs []models.RestStub
	routes := map[string]bool{}
	var walk func([]collectionItem, string) error
	walk = func(items []collectionItem, prefix string) error {
		for _, item := range items {
			name := prefix + item.Name
			if item.Item != nil {
				if err := walk(item.Item, name+"/"); err != nil {
					return err
				}
				continue
			}
			var req collectionRequest
			if err := json.Unmarshal(item.Request, &req); err != nil {
				var rawURL string
				if json.Unmarshal(item.Request, &rawURL) != nil {
					return fmt.Errorf("%s: invalid request", name)
				}
				req.URL, _ = json.Marshal(rawURL)
			}
			if req.Method == "" {
				req.Method = "GET"
			}
			examples := item.Response
			if len(examples) == 0 {
				examples = []collectionExample{{Code: 200}}
			}
			groups := map[string]int{}
			steps := map[int][]models.ResponseStep{}
			for _, ex := range examples {
				effective := req
				if ex.OriginalRequest != nil {
					if ex.OriginalRequest.Header != nil {
						effective.Header = ex.OriginalRequest.Header
					}
					if ex.OriginalRequest.Body != nil {
						effective.Body = ex.OriginalRequest.Body
					}
					if len(ex.OriginalRequest.URL) > 0 {
						effective.URL = ex.OriginalRequest.URL
					}
					if ex.OriginalRequest.Method != "" {
						effective.Method = ex.OriginalRequest.Method
					}
				}
				path, query, err := collectionRoute(effective, vars)
				if err != nil {
					return fmt.Errorf("%s: %w", name, err)
				}
				headers := map[string]string{}
				for _, h := range ex.Header {
					if !h.Disabled {
						key := http.CanonicalHeaderKey(h.Key)
						switch key {
						case "Connection", "Transfer-Encoding", "Content-Length":
							continue
						}
						if _, ok := headers[key]; ok {
							return fmt.Errorf("%s: repeated response header %s", name, key)
						}
						headers[key] = h.Value
					}
				}
				headerJSON, _ := json.Marshal(headers)
				if ex.Code < 100 || ex.Code > 599 {
					return fmt.Errorf("%s: invalid response status", name)
				}
				stub := models.RestStub{Name: name, ProjectId: project, Method: effective.Method, Path: path, QueryParams: query, Type: "text", ResponseBody: ex.Body, ResponseHeaders: string(headerJSON), ResponseStatus: ex.Code, ResponseSequence: "[]"}
				if matchRequest {
					stub.RequestConditions, err = collectionMatchers(effective, vars)
					if err != nil {
						return fmt.Errorf("%s: %w", name, err)
					}
				}
				key := importRouteKey(stub)
				remaining -= len(key) + len(name) + len(ex.Body) + len(headerJSON)
				if remaining < 0 {
					return errors.New("expanded Postman examples exceed 20 MiB")
				}
				index, exists := groups[key]
				if !exists {
					if routes[key] {
						return fmt.Errorf("%s: duplicate request route", name)
					}
					routes[key] = true
					if len(groups) > 0 {
						stub.Name = fmt.Sprintf("%s (%d)", name, len(groups)+1)
					}
					if err := validateRestStub(stub); err != nil {
						return fmt.Errorf("%s: %w", name, err)
					}
					index = len(stubs)
					groups[key] = index
					stubs = append(stubs, stub)
				}
				body := ex.Body
				steps[index] = append(steps[index], models.ResponseStep{Body: &body, Status: ex.Code, Headers: string(headerJSON)})
			}
			for i, variants := range steps {
				if len(variants) > 1 {
					encoded, _ := json.Marshal(variants)
					stubs[i].ResponseSequence = string(encoded)
					if err := validateRestStub(stubs[i]); err != nil {
						return fmt.Errorf("%s: %w", name, err)
					}
				}
			}
		}
		return nil
	}
	err := walk(items, "")
	return stubs, err
}

func parseCollection(data []byte, project int, matchRequest bool) ([]models.RestStub, error) {
	var coll struct {
		Item     []collectionItem
		Variable []collectionHeader
		Info     struct{ Schema string }
	}
	if json.Unmarshal(data, &coll) != nil || coll.Item == nil || !(strings.HasSuffix(coll.Info.Schema, "/v2.1.0/collection.json") || strings.HasSuffix(coll.Info.Schema, "/v2.0.0/collection.json")) {
		return nil, errors.New("expected a Postman v2.0 or v2.1 collection")
	}
	vars := map[string]string{}
	for _, v := range coll.Variable {
		if !v.Disabled {
			vars[v.Key] = v.Value
		}
	}
	return collectionStubs(coll.Item, vars, project, matchRequest)
}

func (service *Rest) ImportPostman(w http.ResponseWriter, r *http.Request) {
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "invalid project", 400)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 5<<20))
	if err != nil {
		http.Error(w, "cannot read collection (5 MiB maximum)", 413)
		return
	}
	stubs, err := parseCollection(data, project, false)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	service.saveImportedStubs(w, r, stubs)
}
