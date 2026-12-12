package rest

import (
	"net/http/httptest"
	"testing"
)

func TestSplitPreservesJSONTypeAndLiteralSeparator(t *testing.T) {
	req := httptest.NewRequest("POST", "/segments?delimiter=.%2A", nil)
	got, err := RenderMessageTemplate(`{"parts":{{split (jsonPath request.body '$.path') request.query.delimiter.first}},"joined":"{{join (split 'one::two' '::') '/'}}"}`, req, []byte(`{"path":".*a.*.*b.*"}`))
	if err != nil || string(got) != `{"parts":["","a","","b",""],"joined":"one/two"}` {
		t.Fatal(string(got), err)
	}
}

func TestSplitInLoopsAndBoundaries(t *testing.T) {
	r := templateRenderer{}
	got, err := r.render(`{{#each (split 'на🚲' '') as |part|}}{{@index}}={{part}};{{/each}}`, 128)
	if err != nil || got != "0=н;1=а;2=🚲;" {
		t.Fatal(got, err)
	}
	for _, source := range []string{`{{split 'abc'}}`, `{{split 'abc' 'a' 'b'}}`, `{{split false ','}}`, `{{split 'abc' delimiter='b'}}`} {
		if got, err := r.render(source, 128); err == nil {
			t.Errorf("accepted %s as %q", source, got)
		}
	}
	r.steps = 65535
	if _, err := r.render(`{{split 'a,b' ','}}`, 128); err == nil {
		t.Fatal("split exceeded remaining work budget")
	}
}
