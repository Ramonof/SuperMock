package models

import (
	"encoding/json"
	"errors"
	"math/big"
	"regexp"
	"strings"
)

type numberOperand struct {
	raw   string
	value decimal
}

var numericText = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?$`)

func parseNumericText(s string) (decimal, error) {
	if !numericText.MatchString(s) {
		return decimal{}, errors.New("expected a decimal number")
	}
	return normalizeDecimal(json.Number(strings.TrimPrefix(s, "+")))
}

func (n *numberOperand) UnmarshalJSON(data []byte) error {
	s := string(data)
	if len(data) > 0 && data[0] == '"' {
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
	}
	value, err := parseNumericText(s)
	if err != nil {
		return err
	}
	*n = numberOperand{string(data), value}
	return nil
}

func (n numberOperand) MarshalJSON() ([]byte, error) { return []byte(n.raw), nil }

type NumberConditions struct {
	Equal   *numberOperand `json:"equalToNumber,omitempty"`
	Greater *numberOperand `json:"greaterThanNumber,omitempty"`
	AtLeast *numberOperand `json:"greaterThanEqualNumber,omitempty"`
	Less    *numberOperand `json:"lessThanNumber,omitempty"`
	AtMost  *numberOperand `json:"lessThanEqualNumber,omitempty"`
}

func (m StringMatcher) usesNumbers() bool {
	if m.NumberConditions.count() != 0 || (m.Not != nil && m.Not.usesNumbers()) {
		return true
	}
	for _, group := range [][]StringMatcher{m.And, m.Or, m.HasExactly, m.Includes} {
		for _, child := range group {
			if child.usesNumbers() {
				return true
			}
		}
	}
	return false
}

func (m NumberConditions) count() int {
	n := 0
	for _, v := range [...]*numberOperand{m.Equal, m.Greater, m.AtLeast, m.Less, m.AtMost} {
		if v != nil {
			n++
		}
	}
	return n
}

func (m NumberConditions) matches(s string) bool {
	actual, err := parseNumericText(s)
	if err != nil {
		return false
	}
	switch {
	case m.Equal != nil:
		return actual == m.Equal.value
	case m.Greater != nil:
		return compareDecimal(actual, m.Greater.value) > 0
	case m.AtLeast != nil:
		return compareDecimal(actual, m.AtLeast.value) >= 0
	case m.Less != nil:
		return compareDecimal(actual, m.Less.value) < 0
	default:
		return compareDecimal(actual, m.AtMost.value) <= 0
	}
}

func decimalSign(d decimal) int {
	if d.digits == "" {
		return 0
	}
	if d.digits[0] == '-' {
		return -1
	}
	return 1
}

func decimalOrder(d decimal, digits string) *big.Int {
	power, _ := new(big.Int).SetString(d.exponent, 10)
	return power.Add(power, big.NewInt(int64(len(digits))))
}

func compareDecimal(a, b decimal) int {
	as, bs := decimalSign(a), decimalSign(b)
	if as != bs {
		return as - bs
	}
	if as == 0 {
		return 0
	}
	ad, bd := strings.TrimPrefix(a.digits, "-"), strings.TrimPrefix(b.digits, "-")
	order := decimalOrder(a, ad).Cmp(decimalOrder(b, bd))
	if order == 0 {
		order = strings.Compare(ad, bd)
	}
	return as * order
}

// CompareJSONNumbers uses the same exact decimal ordering as numeric request matchers.
func CompareJSONNumbers(a, b json.Number) (int, error) {
	left, err := parseNumericText(a.String())
	if err != nil {
		return 0, err
	}
	right, err := parseNumericText(b.String())
	if err != nil {
		return 0, err
	}
	return compareDecimal(left, right), nil
}
