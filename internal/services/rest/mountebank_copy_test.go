package rest

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func serveMBCopy(t *testing.T, source, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	data, count, err := PrepareMountebankImport([]byte(source), 1, 0)
	if err != nil || count == 0 {
		t.Fatal("CLI:", count, err)
	}
	store := &testStore{}
	if out := importMB(store, string(data), ""); out.Code != 200 || store.batchCalls != 1 {
		t.Fatal("import:", out.Code, out.Body.String())
	}
	saved, err := json.Marshal(store.saved)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(saved, &store.stubs); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/projects/1"+path, strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	out := httptest.NewRecorder()
	newTestService(store).ServeStub(out, req)
	return out
}

const mbRegexDoc = `{"protocol":"http","stubs":[{"responses":[{"is":{
 "statusCode":"${code}","headers":{"X-Ref":"${ref}","Set-Cookie":["a=NAME[1]","b=NAME[2]"],"Content-Length":"1"},
 "body":"NAME / NAME[0] / NAME[1] / NAME[2] / NAME[3] / BODY / ${method} / {{request.method}}"
 },"behaviors":[
 {"copy":{"from":"path","into":"${code}","using":{"method":"regex","selector":"[0-9]+"}}},
 {"copy":{"from":{"headers":"x-ref"},"into":"${ref}","using":{"method":"regex","selector":".+"}}},
 {"wait":0},
 {"copy":{"from":{"query":"name"},"into":"NAME","using":{"method":"regex","selector":"^([a-z]+)-([a-z]+)$","options":{"ignoreCase":true}}}},
 {"copy":{"from":"body","into":"BODY","using":{"method":"regex","selector":"^id=.+$","options":{"multiline":true}}}},
 {"copy":{"from":"method","into":"${method}","using":{"method":"regex","selector":".+"}}}
 ]}]}]}`

func TestMountebankCopyRegex(t *testing.T) {
	out := serveMBCopy(t, mbRegexDoc, "/http/202?NaMe=Ab-Cd&name=wrong", "first\nid=42\nlast", map[string]string{"X-Ref": "abc"})
	want := "Ab-Cd / Ab-Cd / Ab / Cd / Ab-Cd[3] / id=42 / POST / {{request.method}}"
	if out.Code != 202 || out.Body.String() != want || out.Header().Get("X-Ref") != "abc" || strings.Join(out.Header().Values("Set-Cookie"), ";") != "a=Ab;b=Cd" || out.Header().Get("Content-Length") != fmt.Sprint(len(want)) {
		t.Fatal(out.Code, out.Body.String(), out.Header())
	}
}

func TestMountebankCopyOrderAndSequence(t *testing.T) {
	source := `{"protocol":"http","defaultResponse":{"headers":{"X-ID":"A"}},"stubs":[{"responses":[
 {"is":{"body":{"label":"A","nested":["A","NONE"],"id":9007199254740993}},"behaviors":[
 {"copy":{"from":{"form":"name"},"into":"A","using":{"method":"regex","selector":".+"}}},
 {"copy":{"from":{"query":"v"},"into":"B","using":{"method":"regex","selector":".+"}}},
 {"copy":{"from":{"query":"absent"},"into":"NONE","using":{"method":"regex","selector":".+"}}}
 ],"repeat":2},{"is":{"statusCode":201,"body":"static A"}}]}]}`
	store := &testStore{}
	if out := importMB(store, source, ""); out.Code != 200 {
		t.Fatal(out.Code, out.Body.String())
	}
	store.stubs = store.saved
	service := newTestService(store)
	for i := 0; i < 4; i++ {
		req := httptest.NewRequest("POST", "/projects/1/run?v=%22%24%7B1%7D", strings.NewReader("NaMe=B"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		out := httptest.NewRecorder()
		service.ServeStub(out, req)
		if i == 2 {
			if out.Code != 201 || out.Body.String() != "static A" || out.Header().Get("X-ID") != "A" {
				t.Fatal(i, out.Code, out.Body.String())
			}
			continue
		}
		var doc struct {
			Label  string
			Nested []string
			ID     int64
		}
		if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &doc) != nil || doc.Label != `"${1}` || strings.Join(doc.Nested, "/") != `"${1}/NONE` || doc.ID != 9007199254740993 || out.Header().Get("X-ID") != doc.Label {
			t.Fatal(i, out.Code, out.Body.String(), out.Header())
		}
	}
}

func TestMountebankCopyRejectsInvalidRules(t *testing.T) {
	for _, rule := range []string{
		`{"copy":{}}`, `{"copy":{"from":"body","into":"","using":{"method":"regex","selector":"."}}}`,
		`{"copy":{"from":"body","into":"T","using":{"method":"regex","selector":"("}}}`,
		`{"copy":{"from":"body","into":"T","using":{"method":"regex","selector":"x"}},"wait":1}`,
		`{"copy":{"from":{"headers":"X","query":"q"},"into":"T","using":{"method":"regex","selector":"x"}}}`,
		`{"copy":{"from":"body","into":"T","using":{"method":"unknown","selector":"x"}}}`,
	} {
		src := `{"protocol":"http","stubs":[{"responses":[{"is":{}}]},{"responses":[{"is":{},"behaviors":[` + rule + `]}]}]}`
		store := &testStore{}
		if out := importMB(store, src, ""); out.Code != 400 || store.batchCalls != 0 {
			t.Errorf("accepted %s: %d", rule, out.Code)
		}
	}
}

func TestMountebankCopyOutputLimits(t *testing.T) {
	if out := serveMBCopy(t, mbRegexDoc, "/http/999", "", nil); out.Code != 500 {
		t.Error("invalid status", out.Code)
	}
	src := `{"protocol":"http","stubs":[{"responses":[{"is":{"headers":{"X-ID":"TOKEN"}},"behaviors":[{"copy":{"from":{"query":"v"},"into":"TOKEN","using":{"method":"regex","selector":"([\\s\\S]+)"}}}]}]}]}`
	if out := serveMBCopy(t, src, "/ok?v=a%0D%0AX-Fake%3A1", "", nil); out.Code != 400 || out.Header().Get("X-Fake") != "" {
		t.Error("header", out.Code)
	}
	if out := serveMBCopy(t, mbRegexDoc, "/http/200", strings.Repeat("a", (1<<20)+1), nil); out.Code != 413 {
		t.Error("body", out.Code)
	}
}

func TestMountebankCopyJSONAndSize(t *testing.T) {
	src := `{"protocol":"http","stubs":[{"responses":[{"is":{"body":{"z":"Q","a":"a\"Q","Q":"Q[3]","n":1.00}},"behaviors":[{"copy":{"from":{"query":"v"},"into":"Q","using":{"method":"regex","selector":".+"}}}]}]}]}`
	out := serveMBCopy(t, src, "/ok?v=%22%5C", "", nil)
	want := `{
    "z": "\"\\",
    "a": "a\"\"\\",
    "\"\\": "\"\\[3]",
    "n": 1.00
}`
	if out.Code != 200 || out.Body.String() != want {
		t.Errorf("%d: %q", out.Code, out.Body.String())
	}
	body := strings.Repeat("x", 1<<20)
	src = `{"protocol":"http","stubs":[{"responses":[{"is":{"body":"QQQQQ"},"behaviors":[{"copy":{"from":"body","into":"Q","using":{"method":"regex","selector":".+"}}}]}]}]}`
	if out = serveMBCopy(t, src, "/ok", body, nil); out.Code != 500 || out.Body.Len() > 100 {
		t.Error(out.Code, out.Body.Len())
	}
}

func TestMountebankCopyKeyCollision(t *testing.T) {
	src := `{"protocol":"http","stubs":[{"responses":[{"is":{"body":{"outer":{"key":"a","existing":"b"}}},"behaviors":[{"copy":{"from":{"query":"key"},"into":"key","using":{"method":"regex","selector":".+"}}}]}]}]}`
	for key, want := range map[string]int{"existing": 500, "new": 200} {
		out := serveMBCopy(t, src, "/ok?kEy="+key, "", nil)
		if out.Code != want || want == 200 && !strings.Contains(out.Body.String(), `"new": "a"`) {
			t.Errorf("%s: %d %s", key, out.Code, out.Body.String())
		}
	}
}

func TestMountebankCopyJSONPath(t *testing.T) {
	doc := `{"protocol":"http","stubs":[{"responses":[{"is":{
 "statusCode":"STATUS","headers":{"X-Name":"TITLE[1]"},
 "body":"TITLE,TITLE[0],TITLE[1] / SKU[1] / YES / NOTE / GROUP / QUERY / MISSING"},
 "behaviors":[
 {"copy":{"from":"body","into":"TITLE","using":{"method":"jsonpath","selector":"$..title"}}},
 {"copy":{"from":"body","into":"STATUS","using":{"method":"jsonpath","selector":"$.code"}}},
 {"copy":{"from":"body","into":"YES","using":{"method":"jsonpath","selector":"$.active"}}},
 {"copy":{"from":"body","into":"NOTE","using":{"method":"jsonpath","selector":"$.note"}}},
 {"copy":{"from":"body","into":"GROUP","using":{"method":"jsonpath","selector":"$.books[?(@.price < 5)].title"}}},
 {"copy":{"from":{"headers":"X-Book"},"into":"SKU","using":{"method":"regex","selector":"id=([0-9]+)"}}},
 {"copy":{"from":{"query":"details"},"into":"QUERY","using":{"method":"jsonpath","selector":"$.code"}}},
 {"copy":{"from":"body","into":"MISSING","using":{"method":"jsonpath","selector":"$.Title"}}}
 ]}]}]}`
	out := serveMBCopy(t, doc, "/ok?details=%7B%22code%22%3A17%7D", `{"books":[{"title":"Alpha","price":12},{"title":"β","price":3}],"code":202,"active":false,"note":null}`, map[string]string{"X-Book": "id=927"})
	if out.Code != 202 || out.Header().Get("X-Name") != "β" || out.Body.String() != "Alpha,Alpha,β / 927 / false / null / β / 17 / MISSING" {
		t.Fatal(out.Code, out.Header(), out.Body.String())
	}
}

func TestMountebankCopyJSONPathMissing(t *testing.T) {
	doc := `{"protocol":"http","stubs":[{"responses":[{"is":{"body":"KEY"},"behaviors":[{"copy":{"from":"body","into":"KEY","using":{"method":"jsonpath","selector":"$.val"}}}]}]}]}`
	for input, want := range map[string]string{`{"val":0}`: "0", `{"val":""}`: "", `{"val":"{{request.method}}"}`: "{{request.method}}", `{"Val":1}`: "KEY", `{"val":2}x`: "KEY", `{}`: "KEY"} {
		out := serveMBCopy(t, doc, "/", input, nil)
		if out.Code != 200 || out.Body.String() != want {
			t.Error(input, out.Code, out.Body.String())
		}
	}
	for _, bad := range []string{`"$.val"` + "x", `"$["`, `"val"`, `"$.val","options":{"ignoreCase":true}`} {
		store := &testStore{}
		if out := importMB(store, strings.Replace(doc, `"$.val"`, bad, 1), ""); out.Code != 400 || store.batchCalls != 0 {
			t.Error(bad, out.Code)
		}
	}
}

func TestMountebankCopyXPath(t *testing.T) {
	doc := `{"protocol":"http","stubs":[{"responses":[{"is":{"headers":{"X-Book":"BOOK[1]"},"body":"BOOK[0] / BOOK / REF / COUNT / NONE"},
 "behaviors":[
 {"copy":{"from":"body","into":"BOOK","using":{"method":"xpath","selector":"//b:Title","ns":{"b":"urn:Book"}}}},
 {"copy":{"from":"body","into":"REF","using":{"method":"xpath","selector":"//b:Title/@id","ns":{"b":"urn:Book"}}}},
 {"copy":{"from":"body","into":"COUNT","using":{"method":"xpath","selector":"count(//b:Title)","ns":{"b":"urn:Book"}}}},
 {"copy":{"from":"body","into":"NONE","using":{"method":"xpath","selector":"//b:title","ns":{"b":"urn:Book"}}}}
 ]}]}]}`
	out := serveMBCopy(t, doc, "/books", `<books xmlns:x="urn:Book"><x:Title id="42">A &amp; B</x:Title><x:Title id="43"><![CDATA[C]]></x:Title></books>`, nil)
	if out.Code != 200 || out.Header().Get("X-Book") != "C" || out.Body.String() != "A & B / A & B / 42 / 2 / NONE" {
		t.Fatal(out.Code, out.Header(), out.Body.String())
	}
	for _, bad := range []string{`<unclosed>`, `<!DOCTYPE x [<!ENTITY t "wrong">]><x>&t;</x>`} {
		out = serveMBCopy(t, doc, "/books", bad, nil)
		if out.Code != 200 || out.Body.String() != "BOOK[0] / BOOK / REF / COUNT / NONE" {
			t.Errorf("invalid XML: %d %s", out.Code, out.Body.String())
		}
	}
	for _, bad := range []string{`"//oops["`, `"//b:Title","options":{}`, `"//b:Title","other":1`} {
		store := &testStore{}
		if out := importMB(store, strings.Replace(doc, `"//b:Title"`, bad, 1), ""); out.Code != 400 || store.batchCalls != 0 {
			t.Error(bad, out.Code)
		}
	}
}

func TestMountebankCopyHeaderNames(t *testing.T) {
	const doc = `{"protocol":"http","stubs":[{"responses":[{"is":{"headers":{"X-TOKEN":["first","TOKEN"],"X-Static":"fixed","content-length":"1"},"body":"TOKEN"},"behaviors":[{"copy":{"from":{"query":"v"},"into":"TOKEN","using":{"method":"regex","selector":"([\\s\\S]+)"}}}]}]}]}`
	out := serveMBCopy(t, doc, "/run?v=Ref", "", nil)
	if out.Code != 200 || strings.Join(out.Header().Values("X-Ref"), ",") != "first,Ref" || out.Header().Get("X-Token") != "" || out.Header().Get("Content-Length") != "3" {
		t.Fatal(out.Code, out.Header(), out.Body.String())
	}
	for _, name := range []string{"sTAtic", "a+b", "bad%0D%0AX-Injected", "bad%3Aname"} {
		out := serveMBCopy(t, doc, "/run?v="+name, "", nil)
		if out.Code != 400 || out.Header().Get("X-Static") != "" || out.Header().Get("X-Injected") != "" {
			t.Error(name, out.Code, out.Header())
		}
	}
	doc2 := strings.Replace(doc, "X-TOKEN", "TOKEN", 1)
	for _, name := range []string{"Content-Type", "Host", "connection", "Transfer-Encoding", "trailer", "UPGRADE", "Proxy-Connection", "keep-alive", "TE"} {
		out := serveMBCopy(t, doc2, "/run?v="+name, "", nil)
		if out.Code != 400 {
			t.Error(name, out.Code, out.Header())
		}
	}
}

func TestMountebankCopyBinaryLength(t *testing.T) {
	const doc = `{"protocol":"http","stubs":[{"responses":[{"is":{"headers":{"Content-Length":"100","Content-Type":"application/octet-stream"},"_mode":"binary","body":"${data}"},"behaviors":[{"copy":{"from":"body","into":"${data}","using":{"method":"regex","selector":".+"}}}]}]}]}`
	for encoded, want := range map[string]string{"AP8=": "\x00\xff", "YWJjZA==": "abcd"} {
		out := serveMBCopy(t, doc, "/bytes", encoded, nil)
		if out.Code != 200 || out.Body.String() != want || out.Header().Get("Content-Length") != fmt.Sprint(len(want)) {
			t.Fatalf("%s: %d %q %v", encoded, out.Code, out.Body.Bytes(), out.Header())
		}
	}
	if out := serveMBCopy(t, doc, "/bytes", "invalid!", nil); out.Code != 500 || out.Header().Get("Content-Length") == "100" {
		t.Fatal(out.Code, out.Header())
	}
	// A rule that can only affect headers cannot make a malformed static body valid.
	for _, src := range []string{doc, strings.Replace(doc, `"Content-Length":"100",`, "", 1)} {
		src = strings.Replace(src, `"body":"${data}"`, `"body":"invalid!"`, 1)
		store := &testStore{}
		if out := importMB(store, src, ""); out.Code != 400 || store.batchCalls != 0 {
			t.Error(out.Code, out.Body.String())
		}
	}
}
