package rest

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestOpenAPIJavaFakerCatalogImport(t *testing.T) {
	props := map[string]map[string]string{}
	for _, group := range []map[string]func() string{openAPIFakers, javaFakerGenerators()} {
		for key := range group {
			props[key] = map[string]string{"type": "string", "x-faker": key}
		}
	}
	if len(props) != 1830 {
		t.Fatalf("unexpected key count %d", len(props))
	}
	raw, err := json.Marshal(props)
	if err != nil {
		t.Fatal(err)
	}
	src := fmt.Sprintf(`{"openapi":"3.0.3","paths":{"/data":{"get":{"responses":{"200":{"content":{"application/json":{"schema":{"type":"object","properties":%s}}}}}}}}}`, raw)
	store, status := importExampleDocument(t, src)
	if status != 200 || len(store.saved) != 1 {
		t.Fatalf("import status %d", status)
	}
	var body map[string]string
	if err = json.Unmarshal([]byte(store.saved[0].ResponseBody), &body); err != nil {
		t.Fatal(err)
	}
	for k := range props {
		if body[k] == "" || strings.Contains(body[k], "#{") {
			t.Errorf("missing or unresolved %s", k)
		}
	}
	for k, want := range map[string]string{"lorem.punctuation.space": " ", "address.country_by_name.united_arab_emirates": "AE", "address.country_by_name.france": "FR", "lorem.punctuation.question_mark": "?"} {
		if body[k] != want {
			t.Errorf("%s: got %q", k, body[k])
		}
	}
}

func TestOpenAPIJavaFakerRoutes(t *testing.T) {
	const doc = `openapi: 3.0.3
paths:
  /stock/{zip}:
    get:
      parameters:
        - {in: path, name: zip, required: true, schema: {type: string, x-faker: address.postcode_by_state.CA}}
        - {in: query, name: plate, required: true, schema: {type: string, x-faker: vehicle.license_plate}}
      responses:
        '200':
          content:
            application/json:
              schema:
                type: object
                properties:
                  manufacturer: {type: string, x-faker: company.name}
                  department: {type: string, x-faker: commerce.department}
                  explicit: {type: string, example: fixed, x-faker: book.author}
                  info: {type: array, items: {type: string, x-faker: address.full_address}}
`
	store, status := importExampleDocumentWithQuery(t, doc, "?generateParameters=true")
	if status != 200 || len(store.saved) != 1 {
		t.Fatalf("import status %d", status)
	}
	stub := store.saved[0]
	var params map[string]string
	if json.Unmarshal([]byte(stub.QueryParams), &params) != nil || !regexp.MustCompile(`^/stock/900[0-9]{2}$`).MatchString(stub.Path) || !regexp.MustCompile(`^[A-Z]{3}-[0-9]{4}$`).MatchString(params["plate"]) {
		t.Fatal(stub.Path, params)
	}
	store.stubs = store.saved
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/projects/1"+stub.Path+"?plate="+url.QueryEscape(params["plate"]), nil)
	newTestService(store).ServeStub(w, req)
	var body struct {
		Manufacturer, Department, Explicit string
		Info                               []string
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Explicit != "fixed" || body.Manufacturer == "" || body.Department == "" || len(body.Info) != 1 || !strings.Contains(body.Info[0], ", ") || strings.Contains(w.Body.String(), "#{") {
		t.Fatalf("%d: %s", w.Code, w.Body.String())
	}
	for _, bad := range []string{"address.postcode_by_state.MISSING", "address.postcode_by_state.CA, maxLength: 3", "'#{Name.first_name}'"} {
		got, code := importExampleDocumentWithQuery(t, strings.Replace(doc, "address.postcode_by_state.CA", bad, 1), "?generateParameters=true")
		if code != 400 || got.batchCalls != 0 {
			t.Fatal(bad, code)
		}
	}
}

func TestOpenAPIJavaFakerMasks(t *testing.T) {
	for key, pattern := range map[string]string{
		"finance.credit_card.visa": `^4[0-9-]+$`, "finance.vat_number.DE": `^DE[0-9]+$`,
		"vehicle.license_plate_by_state.MT": `^[0-9A-Z-]+$`, "app.version": `^[0-9.]+$`,
		"star_wars.call_sign": `^[A-Za-z]+ (Leader|[0-9])$`, "address.full_address": `^.+, .+, [A-Z]{2} [0-9]{5}(-[0-9]{4})?$`,
		"id_number.valid":   `^[0-9]{3}-[0-9]{2}-[0-9]{4}$`,
		"company.buzzwords": `^\S.* \S.* \S.*$`, "nation.flag": `^([\x{1F1E6}-\x{1F1FF}]{2}|\x{1F3F4}[\x{E0061}-\x{E007A}]{5}\x{E007F})$`,
	} {
		re := regexp.MustCompile(pattern)
		for range 100 {
			value := openAPIFakerGenerator(key)()
			if !re.MatchString(value) {
				t.Fatalf("%s: %q", key, value)
			}
			if key == "finance.credit_card.visa" {
				s := strings.ReplaceAll(value, "-", "")
				if withLuhnCheck(s[:len(s)-1]) != s {
					t.Fatal("incorrect check digit")
				}
			}
		}
	}
	if fillJavaFakerMask("programming_language.name", "C#") != "C#" || fillJavaFakerMask("markdown.headers", "###") != "###" {
		t.Fatal("changed literal punctuation")
	}
}

func TestJavaFakerDictionaryReferences(t *testing.T) {
	var data map[string][]string
	if err := json.Unmarshal(javaFakerEnglish, &data); err != nil {
		t.Fatal(err)
	}
	for key, values := range data {
		if len(values) == 0 {
			t.Fatal("empty list", key)
		}
		for _, v := range values {
			refs := javaFakerRef.FindAllStringSubmatch(v, -1)
			if strings.Count(v, "#{") != len(refs) {
				t.Fatalf("%s: invalid reference in %q", key, v)
			}
			for _, ref := range refs {
				if javaFakerGenerators()[ref[1]] == nil {
					t.Fatalf("%s: unknown reference %s", key, ref[1])
				}
			}
		}
	}
}
