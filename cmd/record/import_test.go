package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"SuperStub/internal/services/rest"
	"github.com/gorilla/mux"
)

func importServer(t *testing.T) (*batchStore, string) {
	t.Helper()
	t.Setenv("SUPERMOCK_TOKEN", "cli-import")
	store := &batchStore{}
	service := rest.New(nil, store, store, nil, nil)
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/projects/{project_id}/wiremock", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer cli-import" || mux.Vars(r)["project_id"] != "42" {
			t.Error("wrong project or credentials")
		}
		service.ImportWireMock(w, r)
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return store, server.URL
}

func runImport(t *testing.T, api, file string, extra ...string) string {
	t.Helper()
	var out bytes.Buffer
	args := []string{"import", "--api", api, file, "--to=cloud:42"}
	if err := runCommand(append(args, extra...), &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

const singleImport = `{"request":{"urlPath":"/test","method":"GET"},"response":{"status":202,"body":"ok"}}`

func TestImportWireMockFiles(t *testing.T) {
	store, api := importServer(t)
	root := t.TempDir()
	writePlayback(t, root, "input.json", singleImport)
	if got := runImport(t, api, filepath.Join(root, "input.json")); got != "imported 1\n" {
		t.Fatal(got)
	}
	writePlayback(t, root, "mappings/nested/a.json", `{"mappings":[{"request":{"url":"/raw"},"response":{"status":200,"bodyFileName":"data/pic"}}]}`)
	writePlayback(t, root, "mappings/z.json", `{"request":{"urlPath":"/text"},"response":{"status":201,"bodyFileName":"message"}}`)
	writePlayback(t, root, "__files/data/pic", "\x00\xff")
	writePlayback(t, root, "__files/message", "ответ")
	writePlayback(t, root, "__files/unrelated", strings.Repeat("x", 21<<20))
	if got := runImport(t, api, root); got != "imported 2\n" {
		t.Fatal(got)
	}
	if fmt.Sprint(store.sizes) != "[1 2]" || store.saved[0].ResponseStatus != 202 || store.saved[1].ResponseBody != "AP8=" || store.saved[2].ResponseBody != "ответ" {
		t.Fatal(store.sizes)
	}
}

func TestImportProjectZIP(t *testing.T) {
	store, api := importServer(t)
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	for name, body := range map[string]string{"root/mappings/a.json": strings.Replace(singleImport, `"body":"ok"`, `"bodyFileName":"ok.txt"`, 1), "root/__files/ok.txt": "from zip"} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(w, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writePlayback(t, root, "archive.zip", data.String())
	runImport(t, api, filepath.Join(root, "archive.zip"))
	if len(store.saved) != 1 || store.saved[0].ResponseBody != "from zip" {
		t.Fatal(store.sizes)
	}
}

func TestImportRefusesPartialOrUnsafeProjects(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test")
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected upload") }))
	defer api.Close()
	root := t.TempDir()
	writePlayback(t, root, "mappings/a.json", singleImport)
	writePlayback(t, root, "private", "hidden")
	invalid := func(args ...string) {
		t.Helper()
		if err := runCommand(append([]string{"import", "--api", api.URL}, args...), io.Discard, io.Discard); err == nil {
			t.Fatal(args)
		}
	}
	invalid(root)
	invalid(root, "--to=local")
	invalid("--to", "42", root, root)
	invalid(root, "--to=3", "--to=4")
	for _, body := range []string{"../private", "/private", `..\\private`, "missing", "{{path}}"} {
		writePlayback(t, root, "mappings/b.json", fmt.Sprintf(`{"request":{"url":"/other"},"response":{"bodyFileName":%q}}`, body))
		invalid(root, "--to=42")
	}
	for _, bad := range []string{singleImport, `{}`, `{"unknown":1}`, "{"} {
		writePlayback(t, root, "mappings/b.json", bad)
		invalid(root, "--to=42")
	}
	writePlayback(t, root, "mappings/b.json", `{"request":{"url":"/other"},"response":{"bodyFileName":"outside/private"}}`)
	if err := os.Mkdir(filepath.Join(root, "__files"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(root, "__files", "outside")); err == nil {
		invalid(root, "--to=42")
	}
}

func TestImportDuplicatePolicyAndResponse(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test")
	root := t.TempDir()
	writePlayback(t, root, "single.json", singleImport)
	writePlayback(t, root, "config.yaml", "import:\n  duplicatePolicy: create_scenarios\n")
	for _, reply := range []string{`{"changed":1}`, `{"changed":null}`, `{"changed":-1}`, `{"imported":1}`, `{}{}`} {
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/projects/42/wiremock/recordings" || r.URL.Query().Get("duplicatePolicy") != "create_scenarios" || len(r.URL.Query().Get("session")) != 36 {
				t.Error(r.URL)
			}
			fmt.Fprint(w, reply)
		}))
		var out bytes.Buffer
		err := runCommand([]string{"import", "--api", api.URL, "--to", "42", filepath.Join(root, "single.json"), "--import-config-file", filepath.Join(root, "config.yaml")}, &out, io.Discard)
		api.Close()
		if reply == `{"changed":1}` {
			if err != nil || out.String() != "changed 1\n" {
				t.Fatal(err, out.String())
			}
		} else if err == nil || out.Len() != 0 {
			t.Fatal(reply)
		}
	}
}

func TestImportHAR(t *testing.T) {
	const entry = `{"request":{"method":"POST","url":"https://host.example/test?q=text","headers":[{"name":"Authorization","value":"secret"}],"postData":{"text":"hello"}},"response":{"status":201,"content":{"text":"AP8=","encoding":"base64","mimeType":"application/octet-stream"},"headers":[{"name":"Set-Cookie","value":"secret"}]}}`
	const raw = `{"log":{"entries":[` + entry + `]}}`
	store, api := importServer(t)
	root := t.TempDir()
	writePlayback(t, root, "input.json", raw)
	runImport(t, api, filepath.Join(root, "input.json"))
	if len(store.saved) != 1 {
		t.Fatal(store.sizes)
	}
	s := store.saved[0]
	if s.Method != "POST" || s.Path != "/test" || !strings.Contains(s.QueryParams, "text") || s.RequestConditions == nil || len(s.RequestConditions.BodyPatterns) != 1 || s.ResponseBody != "AP8=" || s.Type != "base64" || s.ResponseStatus != 201 || strings.Contains(fmt.Sprint(s), "secret") {
		t.Fatal(s)
	}
	t.Setenv("SUPERMOCK_TOKEN", "token")
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "secret") || !strings.Contains(string(body), "hello") || r.URL.Query().Get("duplicatePolicy") != "ignore" {
			t.Errorf("incorrect HAR payload %s", body)
		}
		fmt.Fprint(w, `{"changed":1}`)
	}))
	defer admin.Close()
	writePlayback(t, root, "input.har", `{"log":{"entries":[`+entry+","+entry+`]}}`)
	writePlayback(t, root, "settings.yaml", "import: {duplicatePolicy: ignore}")
	runImport(t, admin.URL, filepath.Join(root, "input.har"), "--import-config-file", filepath.Join(root, "settings.yaml"))
	for _, bad := range []string{`{"log":{}}`, `{"log":{"entries":[]}}`, strings.Replace(raw, "201", "0", 1), strings.Replace(raw, `"log"`, `"request":{},"log"`, 1)} {
		writePlayback(t, root, "invalid.har", bad)
		if _, err := (options{}).readImport(filepath.Join(root, "invalid.har"), rest.ImportFileOptions{}); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestImportPostman(t *testing.T) {
	const collection = `{"info":{"schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"variable":[{"key":"tag","value":"red"}],"item":[{"name":"folder","item":[{"name":"create","request":{"method":"POST","url":"{{host}}/things/:id","header":[{"key":"X-Tag","value":"{{tag}}"},{"key":"authorization","value":"secret"},{"key":"X-Disabled","value":"ignored","disabled":true}],"body":{"mode":"raw","raw":"{\"tag\":\"{{tag}}\"}"}},"response":[{"code":201,"body":"ok"},{"code":409,"body":"repeat"}]}]}]}`
	store, api := importServer(t)
	root := t.TempDir()
	writePlayback(t, root, "collection.json", collection)
	runImport(t, api, filepath.Join(root, "collection.json"))
	if len(store.saved) != 2 {
		t.Fatal(store.sizes)
	}
	a, b := store.saved[0], store.saved[1]
	if a.ResponseStatus != 201 || b.ResponseStatus != 409 || b.ResponseBody != "repeat" || a.Path != "/things/{id}" || a.Method != "POST" || !strings.HasPrefix(a.Name, "folder/create") {
		t.Fatal(a, b)
	}
	c := a.RequestConditions
	if c == nil || len(c.Headers) != 1 || c.Headers["X-Tag"].EqualTo == nil || *c.Headers["X-Tag"].EqualTo != "red" || len(c.BodyPatterns) != 1 {
		t.Fatal(c)
	}
	if a.ScenarioRule() == nil || b.ScenarioRule() == nil || a.ScenarioRule().Name != b.ScenarioRule().Name || a.ScenarioRule().Required != "Started" || a.ScenarioRule().Next != b.ScenarioRule().Required || b.ScenarioRule().Next != "Started" {
		t.Fatal(a.ScenarioRule(), b.ScenarioRule())
	}
}

func TestImportPostmanForms(t *testing.T) {
	const collection = `{"info":{"schema":"https://schema.getpostman.com/json/collection/v2.0.0/collection.json"},"item":[{"name":"submit","request":{"method":"POST","url":"/submit","header":"X-Tag: yes\r\nCookie: private","body":{"mode":"urlencoded","urlencoded":[{"key":"a","value":"1"}]}}}]}`
	store, api := importServer(t)
	root := t.TempDir()
	path := filepath.Join(root, "collection.json")
	writePlayback(t, root, "collection.json", collection)
	runImport(t, api, path)
	if len(store.saved) != 1 || store.saved[0].ResponseStatus != 200 {
		t.Fatal(store.sizes)
	}
	c := store.saved[0].RequestConditions
	if c == nil || len(c.Headers) != 1 || c.FormParameters["a"].EqualTo == nil || *c.FormParameters["a"].EqualTo != "1" {
		t.Fatal(c)
	}
	for _, bad := range []string{strings.Replace(collection, "2.0.0", "1.0.0", 1), strings.Replace(collection, "urlencoded", "file", 1), strings.Replace(collection, "yes", "{{missing}}", 1)} {
		writePlayback(t, root, "collection.json", bad)
		if _, err := (options{}).readImport(path, rest.ImportFileOptions{}); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestImportOpenAPI(t *testing.T) {
	store, api := importServer(t)
	root := t.TempDir()
	writePlayback(t, root, "spec.yaml", `openapi: 3.0.3
info: {title: CLI, version: '1'}
paths:
  /things/{id}:
    get:
      operationId: lookup
      responses:
        '200':
          description: found
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Thing'}
components:
  schemas:
    Thing:
      type: object
      required: [tag]
      properties:
        tag: {type: string, enum: [blue]}
`)
	runImport(t, api, filepath.Join(root, "spec.yaml"))
	if len(store.saved) != 1 || store.saved[0].Name != "lookup" || store.saved[0].Path != "/things/{id}" || store.saved[0].ResponseBody != `{"tag":"blue"}` {
		t.Fatal(store.saved)
	}
	const raw = `{"openapi":"3.1.0","paths":{"/items":{"post":{"responses":{"201":{"content":{"text/plain":{"example":"created"}}}}}}}}`
	writePlayback(t, root, "spec.json", raw)
	runImport(t, api, filepath.Join(root, "spec.json"))
	if len(store.saved) != 2 || store.saved[1].Method != "POST" || store.saved[1].ResponseStatus != 201 || store.saved[1].ResponseBody != "created" {
		t.Fatal(store.saved)
	}
	for _, bad := range []string{`{"openapi":"3.0.0","paths":null}`, `{"openapi":"2.0","paths":{}}`, `openapi: 3.0.1
paths: {"/bad": {get: {responses: {"200": {$ref: 'file:///other.yaml'}}}}}`} {
		writePlayback(t, root, "bad.yml", bad)
		if _, err := (options{}).readImport(filepath.Join(root, "bad.yml"), rest.ImportFileOptions{}); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestImportSwagger(t *testing.T) {
	const spec = `swagger: "2.0"
info: {title: Example, version: "1"}
basePath: /api/v1
paths:
  /example:
    get:
      responses:
        "200":
          description: OK
          schema: {type: string, default: alternate}
          examples:
            application/json: chosen
  /schema:
    get:
      responses:
        "200":
          description: OK
          schema: {$ref: "#/definitions/Tag"}
  /plain:
    post:
      responses:
        "201": {$ref: "#/responses/Created"}
definitions:
  Tag: {type: string, enum: [blue]}
responses:
  Created:
    description: OK
    examples: {text/plain: ready}
`
	store, api := importServer(t)
	root := t.TempDir()
	writePlayback(t, root, "swagger.yml", spec)
	runImport(t, api, filepath.Join(root, "swagger.yml"))
	if len(store.saved) != 3 {
		t.Fatal(store.sizes)
	}
	expected := map[string]string{"/api/v1/example": `"chosen"`, "/api/v1/schema": `"blue"`, "/api/v1/plain": "ready"}
	for _, s := range store.saved {
		if s.ResponseBody != expected[s.Path] {
			t.Fatal(s.Path, s.ResponseBody)
		}
		delete(expected, s.Path)
	}
	if len(expected) != 0 {
		t.Fatal(expected)
	}
	for _, bad := range []string{strings.Replace(spec, "#/definitions/Tag", "file:///untrusted.yaml", 1), strings.Replace(spec, "2.0", "1.2", 1), `{"swagger":"2.0","paths":{"/test":null}}`, `{"swagger":"2.0","paths":{"/test":{"get":{"responses":{"200":null}}}}}`} {
		writePlayback(t, root, "bad.json", bad)
		if _, err := (options{}).readImport(filepath.Join(root, "bad.json"), rest.ImportFileOptions{}); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestImportRuleTransformations(t *testing.T) {
	store, api := importServer(t)
	root := t.TempDir()
	writePlayback(t, root, "input.json", `{"mappings":[{"name":"match","request":{"method":"POST","url":"/before?q=blue","headers":{"x-plan":{"equalTo":"original"}},"bodyPatterns":[{"equalToJson":"{\"id\":1}"}]},"response":{"status":201,"body":"result"}},{"name":"unchanged","request":{"method":"GET","urlPath":"/other"},"response":{"status":200}}]}`)
	rules := `import:
  stubTemplateTransformationRules:
    - filter:
        request:
          method: POST
          urlPath: /before
          bodyPatterns: [{matchesJsonPath: "$.id"}]
      template:
        request:
          urlPath: /after
          headers: {X-Plan: {equalTo: first}, X-New: {equalTo: added}}
          queryParameters: {q: {equalTo: "{{recordedValue}}"}}
    - filter:
        request:
          urlPath: /before
          headers: {X-Plan: {equalTo: original}}
      template:
        request:
          headers: {X-Plan: {equalTo: final}}
`
	writePlayback(t, root, "settings.yaml", rules)
	runImport(t, api, filepath.Join(root, "input.json"), "--import-config-file", filepath.Join(root, "settings.yaml"))
	if len(store.saved) != 2 {
		t.Fatal(store.sizes)
	}
	s := store.saved[0]
	if s.Path != "/after" || s.Name != "match" || s.ResponseBody != "result" || s.ResponseStatus != 201 || s.QueryParams != `{"q":"blue"}` || store.saved[1].Path != "/other" || store.saved[1].RequestConditions != nil {
		t.Fatal(store.saved)
	}
	h := s.RequestConditions.Headers
	if len(h) != 2 || h["X-Plan"].EqualTo == nil || *h["X-Plan"].EqualTo != "final" || h["X-New"].EqualTo == nil || *h["X-New"].EqualTo != "added" {
		t.Fatal(h)
	}
}

func TestImportRulesAcrossFormats(t *testing.T) {
	for name, data := range map[string]string{
		"example.har":          `{"log":{"entries":[{"request":{"method":"GET","url":"https://host/one"},"response":{"status":200}}]}}`,
		"example.postman.json": `{"info":{"schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"item":[{"name":"one","request":"/one"}]}`,
		"spec.yaml": `openapi: 3.0.3
paths: {"/one": {get: {responses: {"200": {description: OK}}}}}`,
		"swagger.json": `{"swagger":"2.0","paths":{"/one":{"get":{"responses":{"200":{"description":"OK"}}}}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			store, api := importServer(t)
			root := t.TempDir()
			writePlayback(t, root, name, data)
			config := writeManifest(t, `import:
  stubTemplateTransformationRules:
    - filter: {request: {method: GET}}
      template: {request: {urlPath: /renamed}}
`)
			runImport(t, api, filepath.Join(root, name), "--import-config-file", config)
			if len(store.saved) != 1 || store.saved[0].Path != "/renamed" {
				t.Fatal(store.saved)
			}
		})
	}
}

func TestImportMissingCapturePreventsUpload(t *testing.T) {
	store, api := importServer(t)
	root := t.TempDir()
	writePlayback(t, root, "mappings/a.json", singleImport)
	config := writeManifest(t, `import:
  stubTemplateTransformationRules:
    - template: {request: {headers: {X-Absent: {equalTo: "{{recordedValue}}"}}}}
`)
	err := runCommand([]string{"import", root, "--api", api, "--to", "42", "--import-config-file", config}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "recordedValue") || len(store.saved) != 0 {
		t.Fatal(err, store.sizes)
	}
}

func TestImportMountebankSelectsOnlyRequestedConfiguration(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "mb-cli")
	store := &batchStore{}
	service := rest.New(nil, store, store, nil, nil)
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/projects/{project_id}/mountebank", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer mb-cli" || mux.Vars(r)["project_id"] != "42" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("wrong destination or credentials")
		}
		data, err := io.ReadAll(r.Body)
		if err != nil || bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte("imposters")) {
			t.Error("sent unselected data or request history")
		}
		r.Body = io.NopCloser(bytes.NewReader(data))
		service.ImportMountebank(w, r)
	})
	server := httptest.NewServer(router)
	defer server.Close()
	root := t.TempDir()
	const one = `{"protocol":"http","requests":["private"],"_links":{"self":"private"},"defaultResponse":{"statusCode":404,"headers":{"X-Fallback":"yes"}},"stubs":[{"matches":["private"],"_links":{"self":"private"},"predicates":[{"not":{"exists":{"query":{"debug":true}}}}],"responses":[{"is":{"statusCode":201,"headers":{},"body":"<ok>"}},{"is":{"statusCode":202}}]}]}`
	writePlayback(t, root, "many.json", `{"imposters":[{"protocol":"tcp","name":"private"},`+one+`]}`)
	writePlayback(t, root, "empty.json", `{"protocol":"https","defaultResponse":{"statusCode":410},"stubs":[]}`)
	if got := runImport(t, server.URL, filepath.Join(root, "many.json"), "--imposter", "2"); got != "imported 2\n" {
		t.Fatal(got)
	}
	if got := runImport(t, server.URL, filepath.Join(root, "empty.json")); got != "imported 1\n" {
		t.Fatal(got)
	}
	if len(store.saved) != 3 || store.saved[0].ResponseBody != "<ok>" || store.saved[0].RequestConditions.Mountebank == nil || store.saved[0].ResponseSequence == "[]" || store.saved[1].ResponseStatus != 404 || store.saved[2].ResponseStatus != 410 {
		t.Fatal(store.saved)
	}
}

func TestImportMountebankFailsBeforeUpload(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "mb-cli")
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected upload") }))
	defer server.Close()
	root := t.TempDir()
	writePlayback(t, root, "many.json", `{"imposters":[{"protocol":"tcp"},{"protocol":"http","stubs":[]}]}`)
	writePlayback(t, root, "mixed.json", `{"imposters":[{"protocol":"http","stubs":[]}],"mappings":[]}`)
	writePlayback(t, root, "wire.json", singleImport)
	writePlayback(t, root, "config.yaml", "import:\n  duplicatePolicy: overwrite\n")
	for _, args := range [][]string{
		{"many.json"}, {"many.json", "--imposter=0"}, {"many.json", "--imposter=1"}, {"many.json", "--imposter=3"},
		{"many.json", "--imposter=2", "--imposter=2"}, {"many.json", "--imposter=2", "--import-config-file", filepath.Join(root, "config.yaml")},
		{"mixed.json"}, {"wire.json", "--imposter=1"}, {".", "--imposter=1"},
	} {
		args[0] = filepath.Join(root, args[0])
		if err := runCommand(append([]string{"import", "--api", server.URL, "--to=42"}, args...), io.Discard, io.Discard); err == nil {
			t.Error(args)
		}
	}
}

func TestImportGeneratedOpenAPIParameters(t *testing.T) {
	const spec = `openapi: 3.1.0
info: {title: Trips, version: '1'}
paths:
  /trips/{id}:
    parameters:
      - {name: id, in: path, required: true, schema: {type: string, enum: [abc]}}
    get:
      parameters:
        - {name: view, in: query, required: true, schema: {type: string, default: summary}}
        - {name: ignored, in: query, schema: {type: string, default: unused}}
      responses:
        200:
          description: ok
          content:
            text/plain:
              examples:
                first: {value: simple}
                second: {value: detail, x-parameter-values: {view: full}}
`
	root := t.TempDir()
	writePlayback(t, root, "spec.yml", spec)
	path := filepath.Join(root, "spec.yml")
	t.Setenv("WMC_IMPORT_GENERATE_PARAMETERS", "")
	writePlayback(t, root, "config.yml", "import: {generate_parameters: true}\n")
	t.Setenv("WMC_VALUES_CONFIG_FILE", filepath.Join(root, "config.yml"))
	for i, args := range [][]string{nil, {"--generate-parameters"}} {
		store, api := importServer(t)
		if i == 1 {
			t.Setenv("WMC_IMPORT_GENERATE_PARAMETERS", "false")
		}
		if out := runImport(t, api, path, args...); out != "imported 2\n" {
			t.Fatal(out)
		}
		if len(store.saved) != 2 {
			t.Fatal(store.sizes)
		}
		a, b := store.saved[0], store.saved[1]
		if a.Path != "/trips/abc" || b.Path != a.Path || a.QueryParams != `{"view":"summary"}` || b.QueryParams != `{"view":"full"}` ||
			a.ResponseBody != "simple" || b.ResponseBody != "detail" {
			t.Fatal(a, b)
		}
	}
	t.Setenv("WMC_IMPORT_GENERATE_PARAMETERS", "true")
	writePlayback(t, root, "config.yml", "import: {generate_parameters: false}\n")
	writePlayback(t, root, "swagger.yml", `swagger: "2.0"
info: {title: Trips, version: "1"}
basePath: /v2
paths:
  /trips/{id}:
    get:
      parameters:
        - {name: id, in: path, required: true, type: string, enum: [trip]}
      responses:
        "200": {description: ok, examples: {text/plain: trip}}
`)
	swagger := filepath.Join(root, "swagger.yml")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "/v2/trips/trip"}, {[]string{"--generate-parameters=false"}, "/v2/trips/{id}"},
	} {
		store, api := importServer(t)
		runImport(t, api, swagger, tc.args...)
		if len(store.saved) != 1 || store.saved[0].Path != tc.want {
			t.Fatal(store.saved)
		}
	}
}

func TestImportGeneratedParametersRejectBeforeUpload(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test")
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected upload") }))
	defer api.Close()
	root := t.TempDir()
	writePlayback(t, root, "mappings/a.json", singleImport)
	writePlayback(t, root, "bad.yml", "openapi: 3.0.3\npaths: {'/bad/{missing}': {get: {responses: {'200': {description: ok}}}}}\n")
	writePlayback(t, root, "mb.json", `{"protocol":"http","stubs":[{"responses":[{"is":{"body":"ok"}}]}]}`)
	writePlayback(t, root, "archive.zip", "PK\x03\x04")
	for _, name := range []string{".", "mappings/a.json", "bad.yml", "mb.json", "archive.zip"} {
		err := runCommand([]string{"import", "--generate-parameters", "--api", api.URL, "--to=42", filepath.Join(root, name)}, io.Discard, io.Discard)
		want := "--generate-parameters"
		if name == "bad.yml" {
			want = "undeclared path parameter"
		}
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "flag provided but not defined") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestImportMountebankLookupSources(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "mb-cli")
	t.Setenv("WMC_IMPORT_LOOKUP_SOURCE", "")
	const selected = `{"protocol":"http","stubs":[{"responses":[
 {"is":{"body":"R[name]"},"behaviors":[{"lookup":{"key":{"from":"path","using":{"method":"regex","selector":".+"}},"fromDataSource":{"csv":{"path":"/private/rows.csv","keyColumn":"ID","delimiter":";"}},"into":"R"}}]},
 {"is":{"body":"R[books]"},"_behaviors":{"lookup":{"key":{"from":"body","using":{"method":"jsonpath","selector":"$.id"}},"fromDataSource":{"csv":{"path":"private/library.txt","keyColumn":"ref","delimiter":"\t"}},"into":"R"}}}
 ]}]}`
	root := t.TempDir()
	writePlayback(t, root, "many.json", `{"imposters":[{"protocol":"tcp"},`+selected+`]}`)
	writePlayback(t, root, "wire.json", singleImport)
	file := filepath.Join(root, "many.json")
	store := &batchStore{}
	service := rest.New(nil, store, store, nil, nil)
	var uploads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uploads.Add(1)
		data, err := io.ReadAll(r.Body)
		if err != nil || r.URL.Path != "/api/v1/projects/42/mountebank" || bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte("delimiter")) ||
			!bytes.Contains(data, []byte(`"path":"fruits"`)) || !bytes.Contains(data, []byte(`"path":"books.csv"`)) {
			t.Error(string(data), err)
		}
		r.Body = io.NopCloser(bytes.NewReader(data))
		service.ImportMountebank(w, mux.SetURLVars(r, map[string]string{"project_id": "42"}))
	}))
	defer server.Close()
	const first = "--lookup-source=/private/rows.csv=fruits"
	const second = "--lookup-source=private/library.txt=books.csv"
	for _, args := range [][]string{
		{file, "--imposter=2", first}, {file, "--imposter=2", first, first, second},
		{file, "--imposter=2", first, second, "--lookup-source=missing=foo"},
		{file, "--imposter=2", first, "--lookup-source=private/library.txt=../bad"},
		{file, "--imposter=2", first, second, "--lookup-source==foo"},
		{filepath.Join(root, "wire.json"), first}, {root, first},
	} {
		err := runCommand(append([]string{"import", "--api", server.URL, "--to=42"}, args...), io.Discard, io.Discard)
		if err == nil || uploads.Load() != 0 {
			t.Fatalf("unexpected upload or success, err=%v", err)
		}
	}
	if got := runImport(t, server.URL, file, "--imposter=2", first, second); got != "imported 1\n" {
		t.Fatal(got)
	}
	if uploads.Load() != 1 || len(store.saved) != 1 || !strings.Contains(store.saved[0].ResponseBody, `"source":"fruits"`) ||
		!strings.Contains(store.saved[0].ResponseSequence, "books.csv") {
		t.Fatal(store.saved)
	}
}

func TestImportWireMockExportPage(t *testing.T) {
	store, api := importServer(t)
	root := t.TempDir()
	const id = "9352b0db-652b-470b-9067-783b9dfda783"
	writePlayback(t, root, "export.json", `{"mappings":[{"id":"`+id+`","uuid":"`+id+`","persistent":true,`+singleImport[1:]+`],"meta":{"total":2}}`)
	if got := runImport(t, api, filepath.Join(root, "export.json")); got != "imported 1\n" || len(store.saved) != 1 || store.saved[0].Path != "/test" {
		t.Fatal(got, store.saved)
	}
}
