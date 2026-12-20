package rest

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
)

// First 18 categories from minimaxir/big-list-of-naughty-strings at
// db33ec7b1d5d9616a88c76394b7d0897bd0b97eb. See blns/LICENSE.
// Retain source order, whitespace and control characters for fixed indexes.
//
//go:embed blns/strings.json
var blnsData []byte

type stringCatalogue struct {
	all        []string
	categories map[string][]string
	slugs      []string
}

var blns = func() stringCatalogue {
	var groups []struct {
		Name   string
		Values []string
	}
	if err := json.Unmarshal(blnsData, &groups); err != nil {
		panic(err)
	}
	c := stringCatalogue{categories: make(map[string][]string)}
	slugify := strings.NewReplacer(" ", "-", "/", "-")
	for _, g := range groups {
		name := strings.ToLower(g.Name)
		slug := slugify.Replace(name)
		c.all = append(c.all, g.Values...)
		c.categories[name] = g.Values
		c.categories[slug] = g.Values
		c.slugs = append(c.slugs, slug)
	}
	return c
}()

func (r *templateRenderer) naughtyString(call *templateHelperCall, scope []loopItem, limit int) (string, error) {
	values := blns.all
	if part, ok := call.options["category"]; ok {
		v, err := r.operandValue(part, scope)
		if err != nil {
			return "", err
		}
		category, ok := v.(string)
		if !ok || len(category) > 128 {
			return "", errors.New("invalid BLNS category")
		}
		values = blns.categories[strings.ToLower(category)]
		if len(values) == 0 {
			return fmt.Sprintf("[ERROR: Unknown BLNS category '%s'. Known: %s]", category, strings.Join(blns.slugs, ", ")), nil
		}
	}
	var index int
	if part, ok := call.options["index"]; ok {
		v, err := r.operandValue(part, scope)
		if err != nil {
			return "", err
		}
		var raw string
		switch n := v.(type) {
		case string:
			raw = n
		case json.Number:
			raw = n.String()
		}
		index, err = strconv.Atoi(raw)
		if err != nil {
			return "", errors.New("BLNS index must be an integer")
		}
		if index < 0 || index >= len(values) {
			return fmt.Sprintf("[ERROR: BLNS index %d is out of range 0-%d]", index, len(values)-1), nil
		}
	} else {
		index = rand.IntN(len(values))
	}
	value := values[index]
	if len(value) > limit || len(value) > maxTemplateOutput-r.randomBytes {
		return "", errors.New("generated template values exceed size limit")
	}
	r.randomBytes += len(value)
	return value, nil
}
