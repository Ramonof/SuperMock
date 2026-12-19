package rest

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
)

func TestMockAuthHeader(t *testing.T) {
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	for _, raw := range []string{`{"equalTo":"robot-key"}`, `{"matches":"robot-[a-z]{3}"}`, `{"and":[{"contains":"robot"},{"doesNotContain":"guest"}]}`} {
		in := mockAuthInput{Kind: "header", Header: "x-api-KEY", Matcher: json.RawMessage(raw)}
		policy, err := in.headerSettings(1)
		if err != nil || policy.Header != "X-Api-Key" {
			t.Fatal(policy, err)
		}
		data, _ := json.Marshal(policy)
		if string(data) != `{"type":"header","header":"X-Api-Key"}` {
			t.Fatal(string(data))
		}
		envelope, _ := base64.StdEncoding.DecodeString(policy.Secret)
		if strings.Contains(string(envelope), "robot") {
			t.Fatal("unencrypted matcher")
		}
		store := &mockAuthTestStore{testStore: &testStore{}, auth: policy}
		service := New(nil, store, store, store, store)
		for _, values := range [][]string{nil, {""}, {"guest"}, {"robot-key", "guest"}, {"robot-key"}} {
			r := httptest.NewRequest("GET", "/projects/1/private", nil)
			for _, value := range values {
				r.Header.Add("X-Api-Key", value)
			}
			r.Header.Set("X-Public", "visible")
			w := httptest.NewRecorder()
			clean := service.authorizeMock(w, r, 1)
			if len(values) == 1 && values[0] == "robot-key" {
				if clean == nil || clean.Header.Get("X-Api-Key") != "" || clean.Header.Get("X-Public") != "visible" {
					t.Fatal("incorrect forwarded headers")
				}
				if service.authorizeMock(w, r, 2) != nil || w.Code != 503 {
					t.Fatal("accepted a different project's matcher")
				}
			} else if clean != nil || w.Code != 401 {
				t.Fatal("accepted invalid header", values)
			}
		}
		store.auth.Header = "X-Renamed"
		w := httptest.NewRecorder()
		if service.authorizeMock(w, httptest.NewRequest("GET", "/", nil), 1) != nil || w.Code != 503 {
			t.Fatal("accepted renamed header")
		}
	}
}

func TestMockAuthHeaderValidationAndLostKey(t *testing.T) {
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", "")
	in := mockAuthInput{Kind: "header", Header: "Authorization", Matcher: json.RawMessage(`{"equalTo":"abc"}`)}
	if _, err := in.headerSettings(1); !errors.Is(err, dbsource.ErrKey) {
		t.Fatal(err)
	}
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	policy, err := in.headerSettings(1)
	if err != nil {
		t.Fatal(err)
	}
	for _, header := range []string{"", "X Bad", "X-Token\n", "host", "Content-Length"} {
		invalid := in
		invalid.Header = header
		if _, err := invalid.headerSettings(1); err == nil {
			t.Fatal(header)
		}
	}
	for _, raw := range []string{`{}`, `{"matches":"["}`, `{"absent":true}`, `{"equalTo":""}`, `{"contains":"a","unexpected":"b"}`} {
		in.Matcher = json.RawMessage(raw)
		if _, err := in.headerSettings(1); err == nil {
			t.Fatal(raw)
		}
	}
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", "")
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "abc")
	if ok, err := matchesCredentialHeader(r, 1, policy); ok || !errors.Is(err, dbsource.ErrKey) {
		t.Fatal(ok, err)
	}
}
