package rest

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestNaughtyStringTemplate(t *testing.T) {
	r := templateRenderer{bodyRead: true, body: `{"group":"Emoji","i":0}`}
	for source, want := range map[string]string{
		"{{naughtyString index=0}}":                             "undefined",
		"{{naughtyString index=42}}":                            "0.00",
		"{{naughtyString index=150}}":                           "😍",
		"{{naughtyString category='eMOJI' index=0}}":            "😍",
		"{{naughtyString category='Numeric Strings' index=23}}": "0.00",
		"{{naughtyString category='numeric-STRINGS' index=23}}": "0.00",
		"{{naughtyString category=(jsonPath request.body '$.group') index=(jsonPath request.body '$.i')}}": "😍",
		"{{naughtyString index=(randomInt lower=0 upper=1)}}":                                              "undefined",
		"{{#each (range 0 2)}}{{naughtyString index=this}}|{{/each}}":                                      "undefined|undef|null|",
		"{{naughtyString category='Emoji' index=13}}":                                                      "[ERROR: BLNS index 13 is out of range 0-12]",
		"{{naughtyString index=-1}}":                                                                       "[ERROR: BLNS index -1 is out of range 0-193]",
	} {
		if got, err := r.render(source, 1024); err != nil || got != want {
			t.Errorf("%s = %q, %v, want %q", source, got, err, want)
		}
	}
	if got, err := r.render("{{{naughtyString category='missing'}}}", 1024); err != nil || !strings.Contains(got, "Unknown BLNS category 'missing'. Known: reserved-strings, numeric-strings") {
		t.Error(got, err)
	}
	for _, source := range []string{"{{naughtyString 1}}", "{{naughtyString type='Emoji'}}", "{{naughtyString index=0 index=1}}", "{{naughtyString index=1.5}}", "{{naughtyString category=false}}"} {
		if _, err := r.render(source, 1024); err == nil {
			t.Error(source)
		}
	}
	if _, err := r.render("{{naughtyString index=0}}", 8); err == nil {
		t.Error("ignored byte limit")
	}
}

func TestNaughtyStringCorpus(t *testing.T) {
	counts := []int{19, 71, 9, 11, 4, 11, 10, 1, 2, 12, 13, 2, 7, 2, 5, 5, 2, 8}
	if len(blns.all) != 194 || len(blns.slugs) != len(counts) {
		t.Fatal("unexpected catalogue size")
	}
	offset := 0
	for i, slug := range blns.slugs {
		values := blns.categories[slug]
		if len(values) != counts[i] {
			t.Fatal(slug, len(values))
		}
		for index, want := range values {
			r := templateRenderer{}
			for _, opt := range []string{fmt.Sprintf("category='%s' index=%d", slug, index), fmt.Sprintf("index=%d", offset+index)} {
				got, err := r.render("{{{toJson (naughtyString "+opt+")}}}", 65536)
				var decoded string
				if err != nil || json.Unmarshal([]byte(got), &decoded) != nil || decoded != want {
					t.Fatalf("%s failed JSON round trip: %v", opt, err)
				}
			}
		}
		offset += len(values)
		r := templateRenderer{}
		got, err := r.render("{{{naughtyString category='"+slug+"'}}}", 65536)
		if err != nil || !slices.Contains(values, got) {
			t.Error(slug, err)
		}
	}
	r := templateRenderer{}
	if got, err := r.render("{{{naughtyString}}}", 65536); err != nil || !slices.Contains(blns.all, got) {
		t.Error("unfiltered random value", err)
	}
}
