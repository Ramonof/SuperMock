package runnerext

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/rest"
)

func TestRunnerExtensionsDataLookup(t *testing.T) {
	q, err := rest.CompilePlaybackDataQuery([]byte(`{"name":"data-exists","parameters":{"id":"stock","query":"sku = '{{request.path.code}}' AND sku = '{{request.headers.X-Item}}' AND sku = '{{request.cookies.product}}' AND sku = '{{jsonPath request.body \"$.item\"}}'"}}`))
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{queries: map[int]*rest.PlaybackDataQuery{1: q}, sources: rest.PlaybackSources{}}
	request := map[string]any{"index": 1, "url": "/cart/box", "method": "POST", "params": map[string]string{"code": "box"}, "headers": map[string][]string{"x-item": {"box"}}, "cookies": map[string][]string{"product": {"box"}}, "body": []byte(`{"item":"box"}`)}
	lookup := func(want string, fail bool) {
		t.Helper()
		line, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := e.lookup(line)
		if (err != nil) != fail || rows != want {
			t.Fatal(rows, err)
		}
	}
	lookup("", false)
	ready := false
	e.sources["stock"] = func() (models.CSVTable, bool) {
		return models.CSVTable{Columns: []string{"sku"}, Rows: [][]string{{"box"}, {"small"}}}, ready
	}
	lookup("", false)
	ready = true
	lookup(`[{"sku":"box"}]`, false)
	request["body"] = []byte(`{"item":"other"}`)
	lookup("", false)
	optional, err := rest.CompilePlaybackDataQuery([]byte(`{"name":"data-exists","parameters":{"id":"stock","matcherEnabled":false,"query":"sku = 'other'"}}`))
	if err != nil {
		t.Fatal(err)
	}
	e.queries[1] = optional
	lookup("[]", false)
	ready = false
	lookup("", false)
	ready = true
	remote, err := rest.CompilePlaybackDataQuery([]byte(`{"name":"data-exists","parameters":{"id":"database:stock","matcherEnabled":false}}`))
	if err != nil {
		t.Fatal(err)
	}
	e.queries[1] = remote
	lookup("", false)
	shared, err := rest.CompilePlaybackDataQuery([]byte(`{"name":"data-exists","parameters":{"id":"project:7:stock","matcherEnabled":false}}`))
	if err != nil || shared.Source() != "project:7:stock" {
		t.Fatal(err, shared)
	}
	e.queries[1] = shared
	lookup("", false)
	e.queries[1] = q
	request["body"] = make([]byte, 1<<20+1)
	lookup("", true)
	delete(request, "body")
	request["index"] = 0
	lookup("", true)
	delete(request, "index")
	lookup("", true)
}

func TestRunnerExtensionsDataLoadValidation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var warning string
	e := &Engine{missing: func(stub, ref string) { warning = stub + "/" + ref }}
	bundle := func(params string) error {
		return e.Load(ctx, []byte(`{"mappings":[{"name":"one","request":{"customMatcher":{"name":"data-exists","parameters":`+params+`}},"response":{}}]}`))
	}
	for _, invalid := range []string{`{}`, `{"id":"stock","query":42}`, `{"id":"stock","query":"qty >"}`, `{"id":"stock","bad":true}`} {
		if err := bundle(invalid); err == nil || !strings.Contains(err.Error(), "mapping 1") {
			t.Fatal(invalid, err)
		}
	}
	if err := bundle(`{"id":"missing"}`); !errors.Is(err, context.Canceled) || warning != "one/missing" {
		t.Fatal(err, warning)
	}
}
