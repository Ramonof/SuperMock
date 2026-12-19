package rest

import (
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"testing"
)

func TestFakerTextMappings(t *testing.T) {
	for key, pattern := range map[string]string{
		"Text.character": `^[a-zA-Z]$`, "Text.lowercaseCharacter": `^[a-z]$`, "Text.uppercaseCharacter": `^[A-Z]$`, "Text.text": `^[a-z]{20,80}$`,
		"Lorem.word": `\S+`, "Lorem.character": `^[a-z]$`, "Lorem.characters": `^[a-z]{255}$`,
		"Lorem.sentence": `\S+ .+\.$`, "Lorem.paragraph": `.+\. .+\. .+\.$`,
		"Hipster.word": `\S`, "Hobby.activity": `\S`, "Coin.flip": `(?i)^(heads|tails)$`,
	} {
		if got := fakerHTTPValue(t, key); !regexp.MustCompile(pattern).MatchString(got) {
			t.Errorf("%s: %q", key, got)
		}
	}
}

func TestFakerTypedWordsAndBool(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	result, err := RenderMessageTemplate(`{"ok":{{random 'Bool.bool'}},"words":{{random 'Lorem.words'}},"size":{{size (random 'Lorem.words')}}}`, req, nil)
	var got struct {
		Ok    *bool
		Words []string
		Size  int
	}
	if err != nil || json.Unmarshal(result, &got) != nil || got.Ok == nil || len(got.Words) != 3 || got.Size != 3 {
		t.Fatal(string(result), err)
	}
	for _, key := range []string{"Bool.bool", "Lorem.words"} {
		generate, err := templateFaker(key)
		if err != nil {
			t.Fatal(err)
		}
		value, size := generate()
		raw, err := json.Marshal(value)
		if err != nil || len(raw) != size {
			t.Fatal(value, size)
		}
		renderer := templateRenderer{randomBytes: maxTemplateOutput - 3}
		if _, err := renderer.render("{{random '"+key+"'}}", 256); err == nil {
			t.Fatal("accepted over-budget", key)
		}
	}
}
