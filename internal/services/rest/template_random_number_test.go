package rest

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestRandomNumberBounds(t *testing.T) {
	for _, tc := range []struct {
		expr         string
		lower, upper float64
	}{
		{"randomInt", math.MinInt32, math.MaxInt32},
		{"randomInt lower=-3 upper=3", -3, 3},
		{"randomInt lower=2147483646", 2147483646, 2147483647},
		{"randomInt upper=-2147483647", -2147483648, -2147483647},
		{"randomDecimal", math.SmallestNonzeroFloat64, math.MaxFloat64},
		{"randomDecimal lower=-10.1 upper=-0.9", -10.1, -.9},
		{"randomDecimal lower=-1.7e308 upper=1.7e308", -1.7e308, 1.7e308},
		{"randomDecimal lower=1 upper=1.0000000000000002", 1, math.Nextafter(1, 2)},
		{"randomDecimal upper=12.5", math.SmallestNonzeroFloat64, 12.5},
	} {
		r := templateRenderer{}
		for range 64 {
			got, err := r.render("{{"+tc.expr+"}}", 256)
			n, parseErr := strconv.ParseFloat(got, 64)
			if err != nil || parseErr != nil || !json.Valid([]byte(got)) || !(n >= tc.lower && n < tc.upper) {
				t.Fatalf("%s: %q %v %v", tc.expr, got, err, parseErr)
			}
			if strings.HasPrefix(tc.expr, "randomInt") && n != math.Trunc(n) {
				t.Fatalf("fractional randomInt: %s", got)
			}
		}
	}
	for _, expr := range []string{"randomInt lower=2 upper=2", "randomInt upper=-2147483648", "randomInt lower=1.2", "randomInt upper=2147483648", "randomDecimal lower=2 upper=-1", "randomDecimal upper='NaN'", "randomDecimal lower='Inf'", "randomDecimal length=4"} {
		if _, err := parseRequestTemplate("{{" + expr + "}}"); err == nil {
			t.Fatal(expr)
		}
	}
}

func TestTypedRandomNumbersAndDynamicBounds(t *testing.T) {
	stub := models.RestStub{ID: 1, Name: "numbers", Path: "/numbers", Method: "POST", Type: "template",
		ResponseHeaders: `{"X-Random":"{{randomInt lower=request.query.low.first upper=(jsonPath request.body '$.upper')}}"}`,
		ResponseBody:    "{{#if (randomInt lower=0 upper=1)}}bad{{else}}zero{{/if}} {{eq (randomInt lower=7 upper=8) 7}} {{lt (randomDecimal lower=3 upper=4) 4}}"}
	store := &testStore{stubs: []models.RestStub{stub}}
	s := newTestService(store)
	for _, tc := range []struct {
		low  string
		code int
	}{{"4", 200}, {"7", 500}, {"bad", 500}} {
		w := httptest.NewRecorder()
		s.ServeStub(w, httptest.NewRequest("POST", "/projects/1/numbers?low="+tc.low, strings.NewReader(`{"upper":5}`)))
		if w.Code != tc.code || w.Code == 200 && (w.Header().Get("X-Random") != "4" || w.Body.String() != "zero true true") {
			t.Fatal(w.Code, w.Header(), w.Body)
		}
	}
}
