package rest

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/woodsbury/decimal128"
)

func validMathOperator(value any) bool {
	switch value {
	case "+", "-", "*", "/", "%":
		return true
	}
	return false
}

func (r *templateRenderer) mathOperand(part templatePart, scope []loopItem) (decimal128.Decimal, error) {
	value, err := r.operandValue(part, scope)
	var zero decimal128.Decimal
	if err != nil {
		return zero, err
	}
	if value == nil && part.field == "previousValue" {
		return zero, nil
	}
	var number string
	switch v := value.(type) {
	case json.Number:
		number = v.String()
	case string:
		number = strings.TrimSpace(v)
	default:
		return zero, errors.New("math requires numeric operands")
	}
	if len(number) > 4096 {
		return zero, errors.New("math operand exceeds size limit")
	}
	n, err := decimal128.Parse(number)
	if err != nil || n.IsNaN() || n.IsInf(0) {
		return zero, errors.New("math requires a finite decimal number")
	}
	return n, nil
}

func (r *templateRenderer) arithmetic(call *templateHelperCall, scope []loopItem) (json.Number, error) {
	operator, err := r.operandValue(call.args[1], scope)
	if err != nil {
		return "", err
	}
	if !validMathOperator(operator) {
		return "", errors.New("unsupported math operator")
	}
	left, err := r.mathOperand(call.args[0], scope)
	if err != nil {
		return "", err
	}
	right, err := r.mathOperand(call.args[2], scope)
	if err != nil {
		return "", err
	}
	var result decimal128.Decimal
	switch operator {
	case "+":
		result = left.Add(right)
	case "-":
		result = left.Sub(right)
	case "*":
		result = left.Mul(right)
	case "/":
		result = left.Quo(right)
	case "%":
		_, result = left.QuoRem(right)
	}
	if result.IsNaN() || result.IsInf(0) {
		return "", errors.New("non-finite math result")
	}
	data, err := result.MarshalJSON()
	return json.Number(data), err
}
