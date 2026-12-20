package mountebank

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLogicalPredicates(t *testing.T) {
	for _, tc := range []struct {
		rule string
		want bool
	}{
		{`{"exists":{"query":{"empty":false,"absent":false,"TAG":true}}}`, true},
		{`{"exists":{"query":{"empty":true}}}`, false},
		{`{"exists":{"query":{"twice":true}}}`, true},
		{`{"equals":{"query":{"tag":["ONE","two"]}}}`, true},
		{`{"equals":{"query":{"tag":["one","three"]}}}`, false},
		{`{"equals":{"query":{"tag":"two"}},"caseSensitive":true}`, false},
		{`{"contains":{"headers":{"X-A":["one","two"],"host":"example"}}}`, true},
		{`{"and":[{"startsWith":{"path":"/p"}},{"not":{"endsWith":{"body":"no"}}}]}`, true},
		{`{"or":[{"matches":{"body":"^ABC$"},"caseSensitive":true},{"equals":{"method":"get"}}]}`, false},
		{`{"matches":{"query":{"missing":"^$"},"form":{"Qty":"[0-9]+"}}}`, true},
	} {
		var p Predicates
		if err := json.Unmarshal([]byte("["+tc.rule+"]"), &p); err != nil {
			t.Fatal(tc.rule, err)
		}
		r := httptest.NewRequest("POST", "/?empty=&tag=one&TAG=two&twice=&twice=", nil)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
		r.Header.Add("X-A", "item one")
		r.Header.Add("X-A", "item two")
		ok, err := p.Matches(r, "/Products", func() ([]byte, error) { return []byte("qty=14"), nil })
		if err != nil || ok != tc.want {
			t.Errorf("%s: got %v, %v", tc.rule, ok, err)
		}
	}
}

func TestShortCircuitAndReadError(t *testing.T) {
	var p Predicates
	if err := json.Unmarshal([]byte(`[{"or":[{"equals":{"path":"/fast"}},{"not":{"contains":{"body":"bad"}}}]}]`), &p); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	failed := errors.New("read error")
	read := func() ([]byte, error) { return nil, failed }
	if ok, err := p.Matches(r, "/fast", read); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := p.Matches(r, "/slow", read); ok || !errors.Is(err, failed) {
		t.Fatal(ok, err)
	}
}

func TestPredicateLimits(t *testing.T) {
	const leaf = `{"exists":{"body":true}}`
	for _, rule := range []string{strings.Repeat(`{"not":`, 17) + leaf + strings.Repeat("}", 17), strings.Repeat(leaf+",", 256) + leaf} {
		var p Predicates
		if err := json.Unmarshal([]byte("["+rule+"]"), &p); err == nil {
			t.Error("accepted overly complex tree")
		}
	}
}

func TestDeepEqualsCompleteHeaders(t *testing.T) {
	var p Predicates
	if err := json.Unmarshal([]byte(`[{"deepEquals":{"headers":{"host":"example.com","X-Tag":["one","two"]}}}]`), &p); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Add("X-Tag", "two")
	r.Header.Add("X-Tag", "ONE")
	if ok, err := p.Matches(r, "/", nil); !ok || err != nil {
		t.Fatal(ok, err)
	}
	r.Header.Set("X-Extra", "1")
	if ok, _ := p.Matches(r, "/", nil); ok {
		t.Fatal("ignored an extra field")
	}
}
