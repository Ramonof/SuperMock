package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
)

// During compilation, resolve literals and defer request-dependent bounds.
func (call *templateHelperCall) numberBounds(r *templateRenderer, scope []loopItem) (float64, float64, error) {
	lower, upper := float64(math.MinInt32), float64(math.MaxInt32)
	if call.name == "randomDecimal" {
		lower, upper = math.SmallestNonzeroFloat64, math.MaxFloat64
	}
	complete := true
	for key, part := range call.options {
		v := part.constant
		if part.field != "constant" {
			if r == nil {
				complete = false
				continue
			}
			var err error
			v, err = r.operandValue(part, scope)
			if err != nil {
				return 0, 0, err
			}
		}
		var text string
		switch number := v.(type) {
		case string:
			text = number
		case json.Number:
			text = number.String()
		}
		var n float64
		var err error
		if call.name == "randomInt" {
			var i int64
			i, err = strconv.ParseInt(text, 10, 32)
			n = float64(i)
		} else {
			n, err = strconv.ParseFloat(text, 64)
		}
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, 0, fmt.Errorf("invalid %s bound for %s", key, call.name)
		}
		if key == "lower" {
			lower = n
		} else {
			upper = n
		}
	}
	if complete && lower >= upper {
		return 0, 0, errors.New("random number lower bound must be less than upper bound")
	}
	return lower, upper, nil
}

func (r *templateRenderer) randomNumber(call *templateHelperCall, scope []loopItem) (json.Number, error) {
	lower, upper, err := call.numberBounds(r, scope)
	if err != nil {
		return "", err
	}
	if call.name == "randomInt" {
		n := int64(lower) + rand.Int64N(int64(upper)-int64(lower))
		return json.Number(strconv.FormatInt(n, 10)), nil
	}
	f := rand.Float64()
	var n float64
	if math.IsInf(upper-lower, 1) {
		n = (1-f)*lower + f*upper
	} else {
		n = lower + f*(upper-lower)
	}
	// Rounding can hit the excluded bound, including for adjacent floats.
	if n >= upper {
		n = math.Nextafter(upper, lower)
	}
	return json.Number(strconv.FormatFloat(n, 'g', -1, 64)), nil
}
