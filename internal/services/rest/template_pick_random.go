package rest

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"strconv"
)

func sampleCount(value any) (int, error) {
	var text string
	switch v := value.(type) {
	case string:
		text = v
	case json.Number:
		text = v.String()
	}
	n, err := strconv.ParseInt(text, 10, 32)
	if err != nil {
		return 0, errors.New("pickRandom count must be an integer")
	}
	return int(n), nil
}

func (r *templateRenderer) pickRandom(call *randomTemplateCall, scope []loopItem) (any, error) {
	first, err := r.operandValue(call.choices[0], scope)
	if err != nil {
		return nil, err
	}
	if first == nil {
		return nil, errors.New("pickRandom requires a value")
	}
	collection, isList := first.([]any)
	length := len(call.choices)
	if isList {
		length = len(collection)
	}
	at := func(i int) (any, error) {
		if isList {
			return collection[i], nil
		}
		if i == 0 {
			return first, nil
		}
		return r.operandValue(call.choices[i], scope)
	}
	var count int
	if part, ok := call.options["count"]; ok {
		value, err := r.operandValue(part, scope)
		if err != nil {
			return nil, err
		}
		count, err = sampleCount(value)
		if err != nil {
			return nil, err
		}
	}
	if count <= 0 {
		if length == 0 {
			return nil, errors.New("cannot pick a single value from an empty list")
		}
		return at(rand.IntN(length))
	}
	count = min(count, length)
	if count > 65536-r.steps {
		return nil, errors.New("too many template sample elements")
	}
	r.steps += count
	result := make([]any, count)
	remaining := maxTemplateOutput
	// Partial Fisher-Yates shuffle. Track only moved positions, leaving
	// the request collection intact even if a later expression reads it.
	moved := make(map[int]int, count)
	index := func(i int) int {
		if v, ok := moved[i]; ok {
			return v
		}
		return i
	}
	for i := range result {
		j := i + rand.IntN(length-i)
		result[i], err = at(index(j))
		if err != nil {
			return nil, err
		}
		// Positional expressions can produce fresh, separately allocated
		// copies of the same data. Bound what we retain as we evaluate them.
		if !isList && !sampleFits(result[i], &remaining) {
			return nil, errors.New("generated template values exceed size limit")
		}
		moved[j] = index(i)
	}
	return result, nil
}

// Check a lower bound on output size before encoding. Several sampled
// arguments can refer to the same large request body or subdocument.
func sampleFits(v any, remaining *int) bool {
	switch value := v.(type) {
	case []any:
		*remaining -= len(value) + 1
		for _, child := range value {
			if *remaining < 0 || !sampleFits(child, remaining) {
				return false
			}
		}
	case *templateJSONObject:
		for k, child := range value.fields {
			*remaining -= len(k) + 3
			if *remaining < 0 || !sampleFits(child, remaining) {
				return false
			}
		}
	case string:
		*remaining -= len(value)
	case json.Number:
		*remaining -= len(value)
	case bool:
		*remaining -= 4
	}
	return *remaining >= 0
}
