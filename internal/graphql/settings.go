package graphql

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"math/rand/v2"
	"regexp"
	"regexp/syntax"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/brianvoe/gofakeit/v7"
)

type textSettings struct {
	Fixed     *string `json:"fixed"`
	MinLength *int    `json:"minLength"`
	MaxLength *int    `json:"maxLength"`
	Pattern   *string `json:"pattern"`
}

type generationSettings struct {
	String textSettings              `json:"string"`
	ID     textSettings              `json:"id"`
	Int    struct{ Min, Max *int32 } `json:"int"`
	Float  struct {
		Min, Max *json.Number
		Scale    *int
	} `json:"float"`
	Boolean  *bool `json:"boolean"`
	ListSize *int  `json:"listSize"`
}

type Generation struct {
	text, id   func() string
	modelInt   func() int32
	modelFloat func() json.Number
	boolean    *bool
	listSize   int
}

func CompileGeneration(data []byte) (*Generation, error) {
	if !json.Valid(data) || len(bytes.TrimSpace(data)) == 0 || bytes.TrimSpace(data)[0] != '{' {
		return nil, errors.New("generation settings must be a JSON object")
	}
	var raw generationSettings
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&raw); err != nil {
		return nil, err
	}
	g := Generation{boolean: raw.Boolean, listSize: 3}
	if raw.ListSize != nil {
		g.listSize = *raw.ListSize
	}
	if g.listSize < 0 || g.listSize > 1000 {
		return nil, errors.New("listSize must be between 0 and 1000")
	}
	var err error
	g.text, err = raw.String.generator(func() string { return "mock-" + strconv.FormatUint(rand.Uint64(), 36) })
	if err != nil {
		return nil, fmt.Errorf("string: %w", err)
	}
	g.id, err = raw.ID.generator(func() string { return strconv.FormatUint(rand.Uint64(), 10) })
	if err != nil {
		return nil, fmt.Errorf("id: %w", err)
	}
	lo, hi := int64(0), int64(math.MaxInt32)
	if raw.Int.Min != nil {
		lo = int64(*raw.Int.Min)
	}
	if raw.Int.Max != nil {
		hi = int64(*raw.Int.Max)
		if raw.Int.Min == nil {
			lo = min(lo, hi)
		}
	}
	if hi < lo {
		return nil, errors.New("int minimum exceeds maximum")
	}
	g.modelInt = func() int32 { return int32(lo + rand.Int64N(hi-lo+1)) }
	g.modelFloat, err = floatGenerator(raw.Float.Min, raw.Float.Max, raw.Float.Scale)
	if err != nil {
		return nil, err
	}
	return &g, nil
}

func (t textSettings) generator(fallback func() string) (func() string, error) {
	length := t.MinLength != nil || t.MaxLength != nil
	if t.Fixed != nil {
		if length || t.Pattern != nil {
			return nil, errors.New("choose a fixed value, lengths or a pattern")
		}
		return func() string { return *t.Fixed }, nil
	}
	if t.Pattern != nil {
		if length {
			return nil, errors.New("choose lengths or a pattern")
		}
		return patternGenerator(*t.Pattern)
	}
	if !length {
		return fallback, nil
	}
	lo, hi := 0, 16
	if t.MinLength != nil {
		lo = *t.MinLength
		hi = max(hi, lo)
	}
	if t.MaxLength != nil {
		hi = *t.MaxLength
	}
	if lo < 0 || hi < lo || hi > 65536 {
		return nil, errors.New("lengths must be ordered and between 0 and 65536")
	}
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	return func() string {
		b := make([]byte, lo+rand.IntN(hi-lo+1))
		for i := range b {
			b[i] = chars[rand.IntN(len(chars))]
		}
		return string(b)
	}, nil
}

func patternGenerator(pattern string) (func() string, error) {
	if len(pattern) > 2048 {
		return nil, errors.New("pattern exceeds 2048 bytes")
	}
	tree, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return nil, err
	}
	if regexBudget(tree) > 65536 {
		return nil, errors.New("pattern expansion exceeds 65536 steps")
	}
	full, err := regexp.Compile("^(?:" + pattern + ")$")
	if err != nil {
		return nil, err
	}
	// Keep a known matching sample for patterns with zero-width assertions.
	valid := func(s string) bool { return utf8.ValidString(s) && len(s) <= 65536 && full.MatchString(s) }
	probe := gofakeit.New(1)
	for i := 0; i < 16; i++ {
		if saved := probe.Regex(pattern); valid(saved) {
			return func() string {
				if v := gofakeit.Regex(pattern); valid(v) {
					return v
				}
				return saved
			}, nil
		}
	}
	return nil, errors.New("cannot generate a matching sample for this pattern")
}

func regexBudget(node *syntax.Regexp) int {
	size := max(1, len(node.Rune))
	for _, sub := range node.Sub {
		size += regexBudget(sub)
		if size > 65536 {
			return 65537
		}
	}
	switch node.Op {
	case syntax.OpStar, syntax.OpPlus:
		size *= 10
	case syntax.OpRepeat:
		size *= max(1, node.Min, min(10, node.Max))
	}
	return min(size, 65537)
}

// Compute interval endpoints on an exact decimal grid. This keeps bounds such
// as 1.15 inclusive even when multiplying by 100 would round in float64.
func floatGenerator(minimum, maximum *json.Number, scaleOption *int) (func() json.Number, error) {
	scale := 2
	if scaleOption != nil {
		scale = *scaleOption
	}
	if scale < 0 || scale > 16 {
		return nil, errors.New("float scale must be between 0 and 16")
	}
	factor := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)
	bound := func(n *json.Number, ceil bool) (*big.Int, error) {
		if v, err := n.Float64(); err != nil || math.IsInf(v, 0) {
			return nil, errors.New("float bound must be finite")
		}
		// Float64 can underflow to zero for a very large negative exponent.
		// Limit exponent magnitude before asking big.Rat to expand it.
		if _, part, has := strings.Cut(strings.ToLower(n.String()), "e"); has {
			exponent, err := strconv.Atoi(part)
			if err != nil || exponent < -1024 || exponent > 1024 {
				return nil, errors.New("float bound exponent out of range")
			}
		}
		r, ok := new(big.Rat).SetString(n.String())
		if !ok {
			return nil, errors.New("invalid float bound")
		}
		num := new(big.Int).Mul(r.Num(), factor)
		q, rem := new(big.Int).DivMod(num, r.Denom(), new(big.Int))
		if ceil && rem.Sign() != 0 {
			q.Add(q, big.NewInt(1))
		}
		return q, nil
	}
	lo := new(big.Int)
	hi := new(big.Int).Mul(factor, big.NewInt(1000))
	var err error
	if minimum != nil {
		lo, err = bound(minimum, true)
		if err != nil {
			return nil, err
		}
		if maximum == nil && hi.Cmp(lo) < 0 {
			hi.Add(lo, factor)
		}
	}
	if maximum != nil {
		hi, err = bound(maximum, false)
		if err != nil {
			return nil, err
		}
		if minimum == nil && lo.Cmp(hi) > 0 {
			lo.Sub(hi, factor)
		}
	}
	if hi.Cmp(lo) < 0 {
		return nil, errors.New("float interval contains no value at this scale")
	}
	width := new(big.Int).Sub(hi, lo)
	return func() json.Number {
		n := new(big.Int).SetUint64(rand.Uint64())
		n.Mul(n, new(big.Int).Add(width, big.NewInt(1))).Rsh(n, 64).Add(n, lo)
		return json.Number(new(big.Rat).SetFrac(n, factor).FloatString(scale))
	}, nil
}
