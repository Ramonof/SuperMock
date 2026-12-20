package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/oasdiff/yaml"
)

type contractStubWriter interface {
	WriteRestStubWithContract(context.Context, models.RestStub, bool, models.OpenAPIProjector) (models.RestStub, error)
}

func (s *Rest) writeContractStub(ctx context.Context, stub models.RestStub, update bool) (models.RestStub, error) {
	writer, ok := s.stubSaver.(contractStubWriter)
	if update {
		writer, ok = s.stubUpdater.(contractStubWriter)
	}
	if ok {
		return writer.WriteRestStubWithContract(ctx, stub, update, func(c models.OpenAPIContract, saved models.RestStub) (string, error) {
			return prototypeDocument(ctx, c, saved)
		})
	}
	if update {
		return s.stubUpdater.UpdateStub(ctx, stub)
	}
	return s.stubSaver.SaveStub(ctx, stub)
}

var errPrototype = errors.New("cannot update OpenAPI contract")

const prototypeMarker = "x-supermock-prototype"

type specObject = map[string]any

func specChild(parent specObject, name string) specObject {
	obj, _ := parent[name].(specObject)
	if obj == nil {
		obj = specObject{}
		parent[name] = obj
	}
	return obj
}

func prototypeDocument(ctx context.Context, c models.OpenAPIContract, stub models.RestStub) (string, error) {
	// Temporary examples must not leak into the durable contract on
	// creation or edit. SaveMappings projects them when promoted.
	if stub.MappingTemporary {
		return c.Document, nil
	}
	// Saved contracts support OpenAPI 3.0/3.1, where QUERY is not an operation.
	// Wildcards and scripts have no concrete OpenAPI operation or example.
	if stub.Path == anyURL || stub.Method == "ANY" || stub.Method == "QUERY" || (stub.Type != "text" && stub.Type != "json" && stub.Type != "base64") {
		return c.Document, nil
	}
	if len(stub.ResponseBody) > 2<<20 {
		return "", fmt.Errorf("%w: example exceeds 2 MiB", errPrototype)
	}
	data := []byte(c.Document)
	if !json.Valid(data) {
		var err error
		data, err = yaml.YAMLToJSON(data)
		if err != nil {
			return "", fmt.Errorf("%w: invalid YAML", errPrototype)
		}
	}
	var doc specObject
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil || doc == nil {
		return "", fmt.Errorf("%w: invalid document", errPrototype)
	}
	if err := addPrototype(doc, stub); err != nil {
		return "", fmt.Errorf("%w: %v", errPrototype, err)
	}
	out, err := json.Marshal(doc)
	if err != nil || len(out) > 2<<20 {
		return "", fmt.Errorf("%w: document exceeds 2 MiB", errPrototype)
	}
	if _, err = compileContract(ctx, string(out), c.ValidateResponses); err != nil {
		return "", fmt.Errorf("%w: %v", errPrototype, err)
	}
	return string(out), nil
}

func addPrototype(doc specObject, stub models.RestStub) error {
	status := stub.ResponseStatus
	if status == 0 {
		status = http.StatusOK
	}
	media := map[string]string{"json": "application/json", "text": "text/plain", "base64": "application/octet-stream"}[stub.Type]
	var headers responseHeaders
	_ = json.Unmarshal([]byte(stub.ResponseHeaders), &headers)
	if value := headers.first("Content-Type"); value != "" {
		parsed, _, err := mime.ParseMediaType(value)
		if err != nil {
			return err
		}
		media = parsed
	}
	paths := specChild(doc, "paths")
	path, code, exampleName, generated := prototypeSource(paths, stub, strconv.Itoa(status), media)
	item := specChild(paths, path)
	if item["$ref"] != nil {
		return errors.New("cannot modify a referenced path")
	}
	method := strings.ToLower(stub.Method)
	op := specChild(item, method)
	if len(op) == 0 {
		op["summary"] = stub.Name
	}
	if op["x-supermock-variants"] != nil {
		return errors.New("edit x-supermock-variants in the contract editor")
	}
	if !generated {
		addPrototypeParameters(doc, item, op, stub)
	}
	r := specChild(specChild(op, "responses"), code)
	if r["$ref"] != nil {
		return errors.New("cannot modify a shared response reference")
	}
	if len(r) == 0 {
		r["description"] = stub.Name
		if !generated {
			r[prototypeMarker] = true
		}
	}
	if stub.Method == "HEAD" || status < 200 || status == 204 || status == 205 || status == 304 {
		return nil
	}
	entry := specChild(specChild(r, "content"), media)
	if len(entry) == 0 && !generated {
		entry[prototypeMarker] = true
	}
	var value any = stub.ResponseBody
	if stub.Type == "json" {
		dec := json.NewDecoder(strings.NewReader(stub.ResponseBody))
		dec.UseNumber()
		if err := dec.Decode(&value); err != nil {
			return err
		}
	}
	if generated && exampleName == "" && entry["examples"] == nil {
		entry["example"] = value
	} else {
		examples := specChild(entry, "examples")
		if prev, ok := entry["example"]; ok {
			examples["original"] = specObject{"x-supermock-inline": true, "value": prev}
			delete(entry, "example")
		}
		if !generated {
			exampleName = "stub-" + strconv.Itoa(stub.ID)
			ex := specChild(examples, exampleName)
			if len(ex) > 0 && ex[prototypeMarker] != true {
				return fmt.Errorf("example %q already exists", exampleName)
			}
			ex[prototypeMarker], ex["summary"] = true, stub.Name
		}
		ex := specChild(examples, exampleName)
		if ex["$ref"] != nil {
			return errors.New("cannot modify a shared example reference")
		}
		ex["value"] = value
	}
	schema, _ := entry["schema"].(specObject)
	if schema == nil || schema[prototypeMarker] == true {
		values := []any{value}
		if examples, ok := entry["examples"].(specObject); ok {
			values = nil
			for _, raw := range examples {
				ex, _ := raw.(specObject)
				if v, ok := ex["value"]; ok {
					values = append(values, v)
				}
			}
		}
		version, _ := doc["openapi"].(string)
		schema = inferPrototypeSchema(values, 0, strings.HasPrefix(version, "3.1."))
		if stub.Type == "base64" {
			schema = specObject{"type": "string", "format": "byte"}
		}
		schema[prototypeMarker] = true
		entry["schema"] = schema
	}
	return nil
}

// Generated routes can contain a sampled ID instead of the document's {id}.
// Locate the source by its persistent key, never by a possibly ambiguous body.
func prototypeSource(paths specObject, stub models.RestStub, code, media string) (string, string, string, bool) {
	if stub.OpenAPISourceKey != nil {
		for path, raw := range paths {
			if path != stub.Path {
				if !strings.Contains(path, "{") {
					continue
				}
				pattern, err := models.NewPathTemplateURL(path, nil)
				if err != nil || !pattern.Accepts(stub.Path, stub.Path) {
					continue
				}
			}
			item, _ := raw.(specObject)
			op, _ := item[strings.ToLower(stub.Method)].(specObject)
			responses, _ := op["responses"].(specObject)
			for status, obj := range responses {
				if status != code && status != "default" && status != code[:1]+"XX" {
					continue
				}
				r, _ := obj.(specObject)
				content, _ := r["content"].(specObject)
				entry, _ := content[media].(specObject)
				examples, _ := entry["examples"].(specObject)
				for name, example := range examples {
					ex, _ := example.(specObject)
					key := name
					if ex["x-supermock-inline"] == true {
						key = ""
					}
					if *openAPISourceKey(path, stub.Method, status, media, key) == *stub.OpenAPISourceKey {
						return path, status, name, true
					}
				}
				if *openAPISourceKey(path, stub.Method, status, media, "") == *stub.OpenAPISourceKey {
					if len(examples) > 0 {
						return path, status, "", false
					}
					return path, status, "", true
				}
			}
		}
	}
	return stub.Path, code, "", false
}

var prototypePathParam = regexp.MustCompile(`\{([^/{}]+)\}`)

// Keep authored parameters, including constraints behind a local component
// reference. Adding a second parameter may either shadow or invalidate them.
func prototypeParameter(doc, p specObject) specObject {
	components, _ := doc["components"].(specObject)
	parameters, _ := components["parameters"].(specObject)
	for hops := 0; hops < len(parameters); hops++ {
		ref, _ := p["$ref"].(string)
		name, ok := strings.CutPrefix(ref, "#/components/parameters/")
		if !ok {
			break
		}
		name, err := url.PathUnescape(name)
		if err != nil {
			break
		}
		p, _ = parameters[name].(specObject)
	}
	return p
}

func addPrototypeParameters(doc, item, op specObject, stub models.RestStub) {
	key := func(in, name string) string {
		if in == "header" {
			name = http.CanonicalHeaderKey(name)
		}
		return in + "/" + name
	}
	params, _ := op["parameters"].([]any)
	seen := map[string]bool{}
	for _, source := range []specObject{item, op} {
		entries, _ := source["parameters"].([]any)
		for _, entry := range entries {
			p, _ := entry.(specObject)
			p = prototypeParameter(doc, p)
			in, _ := p["in"].(string)
			name, _ := p["name"].(string)
			seen[key(in, name)] = true
		}
	}
	add := func(in, name string) {
		if name == "" || seen[key(in, name)] {
			return
		}
		seen[key(in, name)] = true
		params = append(params, specObject{"name": name, "in": in, "required": in == "path", "schema": specObject{"type": "string"}})
	}
	for _, m := range prototypePathParam.FindAllStringSubmatch(stub.Path, -1) {
		add("path", m[1])
	}
	var query map[string]string
	_ = json.Unmarshal([]byte(stub.QueryParams), &query)
	for _, name := range slices.Sorted(maps.Keys(query)) {
		add("query", name)
	}
	// Only names belong in published documentation. Another stub for this
	// operation may accept requests without these fields.
	if c := stub.RequestConditions; c != nil {
		addFields := func(in string, fields map[string]models.StringMatcher) {
			for _, name := range slices.Sorted(maps.Keys(fields)) {
				if absent := fields[name].Absent; absent != nil && *absent {
					continue
				}
				if in == "header" {
					switch http.CanonicalHeaderKey(name) {
					case "Accept", "Content-Type", "Authorization", "Proxy-Authorization", "Cookie", "Set-Cookie":
						continue
					}
				}
				add(in, name)
			}
		}
		addFields("query", c.QueryParameters)
		addFields("query", c.FoldedQueryParameters)
		addFields("header", c.Headers)
		addFields("cookie", c.Cookies)
	}
	if len(params) > 0 {
		op["parameters"] = params
	}
}

// Infer only constraints shared by all examples. Optional properties and
// mixed arrays must not invalidate previously saved mock responses.
func inferPrototypeSchema(values []any, depth int, dialect31 bool) specObject {
	schema := specObject{}
	if depth > 32 {
		return schema
	}
	kinds := map[string]bool{}
	props := map[string][]any{}
	var items []any
	for _, v := range values {
		t := "string"
		switch x := v.(type) {
		case nil:
			t = "null"
		case bool:
			t = "boolean"
		case json.Number:
			t = "integer"
			if strings.ContainsAny(string(x), ".eE") {
				t = "number"
			}
		case specObject:
			t = "object"
			for key, val := range x {
				props[key] = append(props[key], val)
			}
		case []any:
			t = "array"
			items = append(items, x...)
		}
		kinds[t] = true
	}
	// A number already covers integers. In 3.1 null belongs to the type
	// set, and items/properties apply only to values of the relevant type.
	if kinds["number"] {
		delete(kinds, "integer")
	}
	if !dialect31 {
		if kinds["null"] {
			schema["nullable"] = true
			delete(kinds, "null")
		}
		if len(kinds) > 1 {
			return specObject{"nullable": true}
		}
	}
	if len(kinds) == 1 {
		for kind := range kinds {
			schema["type"] = kind
		}
	} else if len(kinds) > 1 {
		schema["type"] = slices.Sorted(maps.Keys(kinds))
	}
	if kinds["array"] {
		schema["items"] = inferPrototypeSchema(items, depth+1, dialect31)
	}
	if kinds["object"] {
		properties := specChild(schema, "properties")
		for key, vs := range props {
			properties[key] = inferPrototypeSchema(vs, depth+1, dialect31)
		}
	}
	return schema
}
