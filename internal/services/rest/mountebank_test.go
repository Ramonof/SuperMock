package rest

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

const mbExample = `{"protocol":"http","name":"Stock","defaultResponse":{"statusCode":404,"headers":{"X-Service":"stock"},"body":"absent"},
"stubs":[{"predicates":[{"equals":{"method":"post","path":"/orders","headers":{"x-mode":"LIVE"},"query":{"view":"full"},"form":{"sku":"A B"}}}],"responses":[
{"is":{"statusCode":201,"body":{"ok":true},"headers":{"X-Stage":"first"}},"repeat":2},
{"is":{"statusCode":202,"body":"AP8=","_mode":"binary"}}]},
{"predicates":[{"startsWith":{"path":"/order"}}],"responses":[{"is":{"statusCode":409}}]}]}`

func importMB(store *testStore, source, query string) *httptest.ResponseRecorder {
	r := mux.SetURLVars(httptest.NewRequest("POST", "/mountebank"+query, strings.NewReader(source)), map[string]string{"project_id": "1"})
	out := httptest.NewRecorder()
	newTestService(store).ImportMountebank(out, r)
	return out
}

func TestMountebankImportsWaitPerResponse(t *testing.T) {
	doc := `{"protocol":"http","stubs":[{"responses":[
		{"is":{"body":"first"},"behaviors":[{"wait":7},{"wait":8}],"repeat":2},
		{"is":{"body":"second"}},
		{"is":{"body":"third"},"_behaviors":{"wait":2}}
	]}]}`
	store := &testStore{}
	out := importMB(store, doc, "")
	if out.Code != 200 || len(store.saved) != 1 || store.saved[0].ResponseDelayMs != 15 {
		t.Fatal(out.Code, out.Body.String(), store.saved)
	}
	base := store.saved[0]
	steps, err := models.ParseResponseSteps(base.ResponseSequence)
	if err != nil || len(steps) != 4 {
		t.Fatal(steps, err)
	}
	for i, want := range []int{15, 15, 0, 2} {
		if got := steps[i].Apply(base).ResponseDelayMs; got != want {
			t.Fatalf("step %d delay %d, want %d", i, got, want)
		}
	}
	single := `{"protocol":"http","stubs":[{"responses":[{"is":{},"behaviors":[{"wait":60000}]}]}]}`
	store = &testStore{}
	out = importMB(store, single, "")
	if out.Code != 200 || len(store.saved) != 1 || store.saved[0].ResponseDelayMs != 60000 || store.saved[0].ResponseSequence != "[]" {
		t.Fatal(out.Code, out.Body.String(), store.saved)
	}
}

func TestMountebankInvalidWaitDoesNotPartiallyImport(t *testing.T) {
	for _, field := range []string{
		`"behaviors":[{"wait":-1}]`, `"behaviors":[{"wait":1.5}]`, `"behaviors":[{"wait":"dynamic"}]`,
		`"behaviors":[{"wait":60000},{"wait":1}]`, `"behaviors":[{}]`, `"behaviors":[{"other":1}]`,
		`"behaviors":[{"wait":1}],"_behaviors":{"wait":2}`,
	} {
		store := &testStore{}
		doc := fmt.Sprintf(`{"protocol":"http","stubs":[{"responses":[{"is":{}}]},{"responses":[{"is":{},%s}]}]}`, field)
		if out := importMB(store, doc, ""); out.Code != 400 || store.batchCalls != 0 {
			t.Fatal(field, out.Code, store.batchCalls)
		}
	}
}

func TestMountebankImportsRoutesDefaultsAndResponseCycle(t *testing.T) {
	store := &testStore{}
	result := importMB(store, mbExample, "")
	if result.Code != 200 || len(store.saved) != 3 || store.batchCalls != 1 {
		t.Fatal(result.Code, result.Body.String(), store.saved)
	}
	const jsonBody = "{\n    \"ok\": true\n}"
	store.stubs = store.saved
	service := newTestService(store)
	for _, tc := range []struct {
		url, body, want string
		code            int
	}{
		{"/ORDERS?VIEW=FuLL", "SKU=a+b", jsonBody, 201}, {"/orders?view=full", "sku=A+B", jsonBody, 201},
		{"/orders?view=full", "sku=A+B", "\x00\xff", 202}, {"/orders?view=full", "sku=A+B", jsonBody, 201},
		{"/orders?view=full", "sku=other", "absent", 409}, {"/else", "", "absent", 404},
	} {
		r := httptest.NewRequest("POST", "/projects/1"+tc.url, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-Mode", "live")
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		if w.Code != tc.code || w.Body.String() != tc.want || (w.Header().Get("X-Service") == "stock") != (tc.code != 201) || (w.Header().Get("X-Stage") == "first") != (tc.code == 201) {
			t.Fatal(tc, w.Code, w.Body.String(), w.Header())
		}
	}
}

func TestMountebankSelectsImposterAndRejectsUnsupportedBatch(t *testing.T) {
	bundle := `{"imposters":[{"protocol":"tcp","stubs":[]},` + mbExample + `]}`
	for _, tc := range []struct {
		doc, query string
		status     int
	}{
		{bundle, "", 400}, {bundle, "?imposter=1", 400}, {bundle, "?imposter=2", 200}, {bundle, "?imposter=3", 400},
		{strings.Replace(mbExample, `{"is":{"statusCode":409}}`, `{"inject":"unsupported"}`, 1), "", 400},
		{strings.Replace(mbExample, `"startsWith"`, `"unknown"`, 1), "", 400},
		{strings.Replace(mbExample, `"repeat":2`, `"repeat":9000000000`, 1), "", 400},
		{strings.Replace(mbExample, `"repeat":2`, `"repeat":0`, 1), "", 400},
		{mbExample + "{}", "", 400},
	} {
		store := &testStore{}
		result := importMB(store, tc.doc, tc.query)
		if result.Code != tc.status || (store.batchCalls == 1) != (tc.status == 200) {
			t.Fatal(tc.query, result.Code, result.Body.String(), store.batchCalls)
		}
	}
	if r := importMB(&testStore{batchErr: storage.ErrConflict}, mbExample, ""); r.Code != 409 {
		t.Fatal(r.Code)
	}
}

func TestMountebankMatchesSearchAndAnchors(t *testing.T) {
	const doc = `{"protocol":"http","defaultResponse":{"statusCode":404},"stubs":[{"predicates":[
 {"matches":{"path":"^/v[0-9]+/(items|parts)$","headers":{"X-Ref":"SKU[.]\\d+"},"query":{"tag":"^fresh","skip":"^$"}}},
 {"matches":{"body":"item.\\S+\\.end"},"caseSensitive":true}
 ],"responses":[{"is":{"statusCode":200,"body":"found"}}]}]}`
	store := &testStore{}
	if w := importMB(store, doc, ""); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	// Use a decoded copy to exercise persisted expressions as well as import.
	data, err := store.saved[0].RequestConditions.Value()
	if err != nil {
		t.Fatal(err)
	}
	var conditions models.RequestConditions
	if err := conditions.Scan(data); err != nil {
		t.Fatal(err)
	}
	store.saved[0].RequestConditions = &conditions
	store.stubs = store.saved
	service := newTestService(store)
	const good = "before\nitem-A.end\nafter"
	for _, tc := range []struct {
		path, body string
		want       int
	}{
		{"/V2/PARTS?TAG=old&TAG=Freshly", good, 200},
		{"/v2/items?tag=fresh&skip=", good, 200},
		{"/v2/items?tag=fresh&skip=1", good, 404},
		{"/v2/items/other?tag=fresh", good, 404},
		{"/v2/items?tag=unfresh", good, 404},
		{"/v2/items?tag=fresh", "Item-A.end", 404},
		{"/v2/items?tag=fresh", "item\nA.end", 404},
		{"/v2/items?tag=fresh", "item\rA.end", 404},
		{"/v2/items?tag=fresh", "item\u2028A.end", 404},
	} {
		req := httptest.NewRequest("POST", "/projects/1"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("X-Ref", "ref: sku.73 !")
		w := httptest.NewRecorder()
		service.ServeStub(w, req)
		if w.Code != tc.want {
			t.Errorf("%+v: got %d %q", tc, w.Code, w.Body.String())
		}
	}
}

func TestMountebankRejectsInvalidExpressionsBeforeSaving(t *testing.T) {
	for _, raw := range []string{`"["`, `"a)(b"`, `"(a)\\1"`, `"(?=abc)"`, `"(?i)abc"`, `null`, `4`} {
		store := &testStore{}
		doc := fmt.Sprintf(`{"protocol":"http","stubs":[{"responses":[{"is":{}}]},{"predicates":[{"matches":{"path":%s}}],"responses":[{"is":{}}]}]}`, raw)
		if w := importMB(store, doc, ""); w.Code != 400 || store.batchCalls != 0 {
			t.Fatal(raw, w.Code, w.Body.String())
		}
	}
}

func TestMountebankLogicalBranchesShareCycle(t *testing.T) {
	const doc = `{"protocol":"http","defaultResponse":{"statusCode":404},"stubs":[{"predicates":[
 {"equals":{"method":"post"}},
 {"or":[{"and":[{"equals":{"path":"/one","query":{"tag":["red","blue"]}}},{"not":{"exists":{"headers":{"X-Block":true}}}}]},
 {"equals":{"path":"/two","form":{"name":"Bob"}},"caseSensitive":true}]}
 ],"responses":[{"is":{"statusCode":201}},{"is":{"statusCode":202}}]}]}`
	store := &testStore{}
	if w := importMB(store, doc, ""); w.Code != 200 || len(store.saved) != 2 {
		t.Fatal(w.Code, w.Body.String(), len(store.saved))
	}
	stub := &store.saved[0]
	data, err := stub.RequestConditions.Value()
	if err != nil {
		t.Fatal(err)
	}
	var cond models.RequestConditions
	if err = cond.Scan(data); err != nil || cond.Count() != 1 || cond.Mountebank == nil {
		t.Fatal(err, cond)
	}
	stub.RequestConditions = &cond
	if _, err = mappingFromStub(*stub); err == nil {
		t.Fatal("export lost logical conditions")
	}
	store.stubs = store.saved
	service := newTestService(store)
	for _, tc := range []struct {
		method, path, body, block string
		want                      int
	}{
		{"POST", "/one?tag=blue&TAG=RED", "", "", 201},
		{"POST", "/one?tag=red", "", "", 404},
		{"POST", "/one?tag=red&tag=blue", "", "yes", 404},
		{"GET", "/two", "name=Bob", "", 404},
		{"POST", "/two", "name=bob", "", 404},
		{"POST", "/two", "name=Alice&name=Bob", "", 202},
		{"POST", "/one?tag=red&tag=blue", "", "", 201},
	} {
		req := httptest.NewRequest(tc.method, "/projects/1"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if tc.block != "" {
			req.Header.Set("X-Block", tc.block)
		}
		w := httptest.NewRecorder()
		service.ServeStub(w, req)
		if w.Code != tc.want {
			t.Errorf("%+v: got %d %q", tc, w.Code, w.Body.String())
		}
	}
}

func TestMountebankInvalidLogicalPredicatesAreAtomic(t *testing.T) {
	for _, rule := range []string{`{"and":[]}`, `{"or":{}}`, `{"not":null}`, `{"not":{"inject":"false"}}`, `{"or":[{"matches":{"path":"["}}]}`, `{"exists":{"query":{"id":"false"}}}`, `{"equals":{"query":{"id":["x",null]}}}`, `{"not":{"equals":{"headers":{"bad name":"x"}}}}`} {
		store := &testStore{}
		doc := fmt.Sprintf(`{"protocol":"http","stubs":[{"responses":[{"is":{}}]},{"predicates":[%s],"responses":[{"is":{}}]}]}`, rule)
		if w := importMB(store, doc, ""); w.Code != 400 || store.batchCalls != 0 {
			t.Fatal(rule, w.Code, w.Body.String())
		}
	}
}

func TestMountebankRejectsAmbiguousImport(t *testing.T) {
	bundle := `{"imposters":[` + mbExample + `,` + mbExample + `]}`
	for _, tc := range []struct{ source, query string }{
		{bundle, "?imposter=1&imposter=2"},
		{mbExample, "?imposter=1&imposter=1"},
		{mbExample, "?imposter=%xx"},
		{mbExample, "?imposter="},
		{mbExample, "?imposter=0"},
		{strings.Replace(mbExample, `"method":"post"`, `"method":"get","method":"post"`, 1), ""},
		{strings.Replace(bundle, `"imposters"`, `"protocol":"http","stubs":[],"imposters"`, 1), "?imposter=2"},
	} {
		store := &testStore{}
		if w := importMB(store, tc.source, tc.query); w.Code != 400 || store.batchCalls != 0 {
			t.Fatal(tc.query, w.Code, w.Body.String(), store.batchCalls)
		}
	}
}

func TestMountebankRepeatedHeadersAndExplicitOverrides(t *testing.T) {
	const source = `{"protocol":"http","defaultResponse":{"statusCode":404,"headers":{"Set-Cookie":["default=1","default=2"]}},"stubs":[{"predicates":[{"equals":{"path":"/items"}}],"responses":[
 {"is":{"statusCode":200,"body":"one"}},
 {"is":{"statusCode":201,"headers":{"set-cookie":["id=3","id=4"],"Content-Length":"100"},"body":"two"}},
 {"is":{"statusCode":202,"headers":{}}}
 ]}]}`
	payload, count, err := PrepareMountebankImport([]byte(source), 1, 0)
	if err != nil || count != 2 {
		t.Fatal(err, count)
	}
	for _, doc := range []string{source, string(payload)} {
		store := &testStore{}
		if w := importMB(store, doc, ""); w.Code != 200 || len(store.saved) != 2 {
			t.Fatal(w.Code, w.Body.String())
		}
		store.stubs = store.saved
		service := newTestService(store)
		for _, tc := range []struct {
			path            string
			status          int
			cookies, length string
		}{
			{"/items", 200, "default=1|default=2", ""},
			{"/items", 201, "id=3|id=4", "3"},
			{"/items", 202, "", ""},
			{"/unknown", 404, "default=1|default=2", ""},
		} {
			w := httptest.NewRecorder()
			service.ServeStub(w, httptest.NewRequest("GET", "/projects/1"+tc.path, nil))
			if w.Code != tc.status || strings.Join(w.Header().Values("Set-Cookie"), "|") != tc.cookies || w.Header().Get("Content-Length") != tc.length || w.Header().Get("Connection") != "close" {
				t.Fatal(tc, w.Code, w.Header())
			}
		}
	}
	for _, bad := range []string{`[]`, `["one",null]`, `["one","two\r\nbad"]`} {
		store := &testStore{}
		doc := strings.Replace(source, `["id=3","id=4"]`, bad, 1)
		if w := importMB(store, doc, ""); w.Code != 400 || store.batchCalls != 0 {
			t.Fatal(w.Code, store.batchCalls)
		}
		if _, _, err := PrepareMountebankImport([]byte(doc), 1, 0); err == nil {
			t.Error("CLI accepted", bad)
		}
	}
}
