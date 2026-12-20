package rest

import (
	"net/http/httptest"
	"testing"
)

func TestMountebankPeerFields(t *testing.T) {
	const doc = `{"protocol":"http","defaultResponse":{"statusCode":404},"stubs":[
 {"predicates":[{"or":[{"equals":{"ip":"192.0.2.7"}},{"deepEquals":{"ip":"2001:db8::7","requestFrom":"2001:db8::7:4567"}}]},{"matches":{"requestFrom":":4567$"}}],
 "responses":[{"is":{"statusCode":201,"body":"PEER at ENDPOINT"},"behaviors":[
 {"copy":{"from":"ip","into":"PEER","using":{"method":"regex","selector":".+"}}},
 {"copy":{"from":"requestFrom","into":"ENDPOINT","using":{"method":"regex","selector":".+"}}}]}]}]}`
	payload, count, err := PrepareMountebankImport([]byte(doc), 1, 0)
	if err != nil || count != 2 {
		t.Fatal(count, err)
	}
	store := &testStore{}
	if w := importMB(store, string(payload), ""); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	store.stubs = store.saved
	svc := newTestService(store)
	for peer, want := range map[string]string{
		"192.0.2.7:4567":     "192.0.2.7 at 192.0.2.7:4567",
		"[2001:db8::7]:4567": "2001:db8::7 at 2001:db8::7:4567",
		"192.0.2.7:3333":     "", "192.0.2.8:4567": "", "[2001:db8::8]:4567": "", "": "",
	} {
		req := httptest.NewRequest("GET", "/projects/1/peer", nil)
		req.RemoteAddr = peer
		req.Header.Set("Forwarded", "for=192.0.2.7:4567")
		req.Header.Set("X-Forwarded-For", "192.0.2.7")
		req.Header.Set("X-Real-IP", "192.0.2.7")
		w := httptest.NewRecorder()
		svc.ServeStub(w, req)
		if want == "" && w.Code != 404 || want != "" && (w.Code != 201 || w.Body.String() != want) {
			t.Errorf("%q: %d %q", peer, w.Code, w.Body.String())
		}
	}
	rejectMBPredicates(t, `{"deepEquals":{"ip":{"name":"bad"}}}`, `{"equals":{"requestFrom":true}}`)
}

func TestMountebankLookupByPeerAddress(t *testing.T) {
	const doc = `{"protocol":"http","stubs":[{"responses":[{"is":{"body":"R[name]"},"behaviors":[{"lookup":{
 "key":{"from":"ip","using":{"method":"regex","selector":".+"}},"fromDataSource":{"csv":{"path":"ips.csv","keyColumn":"ip"}},"into":"R"}}]}]}]}`
	svc, store := mbLookupService(t, doc)
	store.data = "ip,name\n2001:db8::1,proxy\n"
	req := httptest.NewRequest("GET", "/projects/4/client", nil)
	req.RemoteAddr = "[2001:db8::1]:4321"
	w := httptest.NewRecorder()
	svc.ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "proxy" {
		t.Fatal(w.Code, w.Body.String())
	}
}
