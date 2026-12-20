package rest

import (
	_ "embed"
	"encoding/json"
)

//go:embed fakerdata/en.json
var fakerEnglishJSON []byte

var dictionaryFakers = func() map[string]func() string {
	var choices map[string][]string
	if err := json.Unmarshal(fakerEnglishJSON, &choices); err != nil {
		panic(err)
	}
	generators := make(map[string]func() string, len(choices))
	for key, values := range choices {
		if len(values) == 0 {
			panic("empty Faker dictionary: " + key)
		}
		generators[key] = fakerChoice(values...)
	}
	return generators
}()
