package rest

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestPickRandomCollection(t *testing.T) {
	r := templateRenderer{bodyRead: true, body: `{"items":[1,2,3,4]}`}
	for _, count := range []struct {
		option string
		size   int
	}{{"2", 2}, {"99", 4}} {
		for range 32 {
			got, err := r.render("{{{pickRandom (jsonPath request.body '$.items') 'ignored' count="+count.option+"}}}", 64)
			var values []int
			if err != nil || json.Unmarshal([]byte(got), &values) != nil || len(values) != count.size {
				t.Fatalf("sample %q, err %v", got, err)
			}
			slices.Sort(values)
			if values[0] < 1 || values[len(values)-1] > 4 || len(slices.Compact(values)) != count.size {
				t.Fatalf("invalid sample %v", values)
			}
		}
	}
	if got, err := r.render("{{jsonPath request.body '$.items'}}", 64); err != nil || got != "[1,2,3,4]" {
		t.Fatalf("source changed: %q %v", got, err)
	}
}

func TestPickRandomExpressions(t *testing.T) {
	r := templateRenderer{bodyRead: true, body: `{"size":2,"items":[{"id":15}],"empty":[]}`}
	for _, tc := range []struct{ source, want string }{
		{"{{pickRandom 'x=<y> }}'}}", "x=&lt;y&gt; }}"},
		{"{{{pickRandom 'x=<y>'}}}", "x=<y>"},
		{"{{eq (pickRandom 9) 9}}", "true"},
		{"{{#if (pickRandom false)}}wrong{{else}}ok{{/if}}", "ok"},
		{"{{{pickRandom 'dup' 'dup' count=(jsonPath request.body '$.size')}}}", `["dup","dup"]`},
		{"{{#each (pickRandom (jsonPath request.body '$.items') count=3) as |item|}}{{item.id}}{{/each}}", "15"},
		{"{{#each (jsonPath request.body '$.items') as |item|}}{{pickRandom item.id}}{{/each}}", "15"},
		{"{{#each (pickRandom (jsonPath request.body '$.empty') count=1)}}bad{{else}}empty{{/each}}", "empty"},
		{"{{pickRandom 12 count=0}}", "12"},
		{"{{pickRandom 1 count=1}}", "[1]"},
	} {
		got, err := r.render(tc.source, 256)
		if err != nil || got != tc.want {
			t.Errorf("%s = %q, %v; want %q", tc.source, got, err, tc.want)
		}
	}
	for _, source := range []string{"{{pickRandom}}", "{{pickRandom count=2}}", "{{pickRandom 1 count=1.2}}", "{{pickRandom 1 count=1 count=2}}", "{{pickRandom 1 unknown=1}}"} {
		if _, err := parseRequestTemplate(source); err == nil {
			t.Error(source)
		}
	}
	for _, source := range []string{"{{pickRandom (jsonPath request.body '$.empty')}}", "{{pickRandom null}}", "{{pickRandom 1 count=(jsonPath request.body '$.items')}}"} {
		if _, err := r.render(source, 256); err == nil {
			t.Error(source)
		}
	}
	r = templateRenderer{bodyRead: true, body: strings.Repeat("a", 20)}
	if _, err := r.render("{{{pickRandom request.body request.body count=2}}}", 32); err == nil {
		t.Fatal("accepted oversized result")
	}
	r.steps = 65535
	if _, err := r.render("{{pickRandom 1 2 count=2}}", 256); err == nil {
		t.Fatal("sample exceeded work limit")
	}
}
