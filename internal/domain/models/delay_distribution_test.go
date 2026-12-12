package models

import (
	"encoding/json"
	"math/rand/v2"
	"testing"
)

func TestDelayDistributionSamples(t *testing.T) {
	var uniform, lognormal DelayDistribution
	if err := json.Unmarshal([]byte(`{"type":"uniform","lower":2,"upper":4}`), &uniform); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"type":"lognormal","median":100,"sigma":0.4,"maxValue":300}`), &lognormal); err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(2, 7))
	var counts [3]int
	below := 0
	for range 30000 {
		v := uniform.sample(r.IntN, r.NormFloat64)
		if v < 2 || v > 4 {
			t.Fatal(v)
		}
		counts[v-2]++
		v = lognormal.sample(r.IntN, r.NormFloat64)
		if v > 300 || v < 0 {
			t.Fatal(v)
		}
		if v < 100 {
			below++
		}
	}
	for _, n := range counts {
		if n < 9600 || n > 10400 {
			t.Fatal(counts)
		}
	}
	if below < 14000 || below > 15600 {
		t.Fatal(below)
	}
	draws := []float64{100, 0}
	got := lognormal.sample(nil, func() float64 { n := draws[0]; draws = draws[1:]; return n })
	if got != 100 || len(draws) != 0 {
		t.Fatal(got, draws)
	}
}

func TestDelayDistributionRejectsInvalidParameters(t *testing.T) {
	for _, raw := range []string{`{}`, `{"type":"uniform","lower":0}`, `{"type":"uniform","lower":2,"upper":1}`, `{"type":"uniform","lower":-1,"upper":0}`,
		`{"type":"uniform","lower":0,"upper":60001}`, `{"type":"uniform","lower":0,"upper":0,"median":1}`, `{"type":"lognormal","median":0,"sigma":1}`,
		`{"type":"lognormal","median":100,"sigma":0}`, `{"type":"lognormal","median":100,"sigma":1,"maxValue":99}`, `{"type":"lognormal","median":100,"sigma":1,"extra":2}`} {
		var d DelayDistribution
		if json.Unmarshal([]byte(raw), &d) == nil {
			t.Fatal(raw)
		}
	}
}
