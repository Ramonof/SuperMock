package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestRecordScenariosAcrossBatchesAndSessions(t *testing.T) {
	config := writeManifest(t, "import: {duplicatePolicy: create_scenarios}\n")
	manifest := writeManifest(t, "services: {orders: {}}\n")
	opts, err := parseOptions([]string{"https://example.org", "--to=local:orders", "--config", manifest, "--import-config-file", config}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	entry := func(body, url string) string {
		return fmt.Sprintf(`{"name":"recorded","request":{"method":"GET","url":%q},"response":{"status":200,"body":%q}}`, url, body)
	}
	sink, err := opts.sink()
	if err != nil {
		t.Fatal(err)
	}
	if err = sink(ctx, "recorded", []byte(entry("first", "/one?x=1"))); err != nil {
		t.Fatal(err)
	}
	batch := bundleStart + strings.Join([]string{entry("second", "/one?x=1"), entry("other", "/one?x=2"), entry("third", "/one?x=1")}, ",") + bundleEnd
	if err = sink(ctx, "", []byte(batch)); err != nil {
		t.Fatal(err)
	}
	_, store := importRecordedBundle(t, opts.directory)
	if len(store.saved) != 4 {
		t.Fatal(len(store.saved))
	}
	states := map[string]string{}
	for _, stub := range store.saved {
		rule := stub.ScenarioRule()
		if rule == nil || !strings.HasPrefix(rule.Name, "scenario-GET-/one-") || strings.Contains(rule.Name, "?") {
			t.Fatal(rule)
		}
		states[stub.ResponseBody] = rule.Name
		want, next := "Started", ""
		switch stub.ResponseBody {
		case "first":
			next = "step-2-" + rule.Name
		case "second":
			want, next = "step-2-"+rule.Name, "step-3-"+rule.Name
		case "third":
			want = "step-3-" + rule.Name
		case "other":
		default:
			t.Fatal(stub.ResponseBody)
		}
		if rule.Required != want || rule.Next != next {
			t.Fatal(stub.ResponseBody, rule)
		}
	}
	if states["first"] != states["second"] || states["second"] != states["third"] || states["other"] == states["first"] {
		t.Fatal(states)
	}
	next, err := opts.sink()
	if err != nil {
		t.Fatal(err)
	}
	if err = next(ctx, "recorded", []byte(entry("fresh", "/one?x=1"))); err != nil {
		t.Fatal(err)
	}
	_, store = importRecordedBundle(t, opts.directory)
	if len(store.saved) != 5 {
		t.Fatal(len(store.saved))
	}
	last := store.saved[4]
	rule := last.ScenarioRule()
	if last.ResponseBody != "fresh" || rule.Name == states["first"] || rule.Required != "Started" || rule.Next != "" || last.EffectivePriority() >= store.saved[0].EffectivePriority() {
		t.Fatal(rule)
	}
	if store.saved[3].ScenarioRule().Next != "" {
		t.Fatal("linked separate recording sessions")
	}
}
