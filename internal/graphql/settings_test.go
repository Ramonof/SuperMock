package graphql

import (
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestGeneratedValueSettings(t *testing.T) {
	options, err := CompileGeneration([]byte(`{"id":{"pattern":"[A-F0-9]+-[0-9]{3}"},"string":{"fixed":""},"int":{"min":-3,"max":0},"float":{"min":1.15,"max":1.15,"scale":2},"boolean":false,"listSize":2}`))
	if err != nil {
		t.Fatal(err)
	}
	schema, err := CompileSchema("type Query { values: [Row!]! } type Row { key:ID! name:String! n:Int! amount:Float! flag:Boolean! }")
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/graphql", nil)
	query := []byte(`{"query":"{ values { key name n amount flag } }"}`)
	id := regexp.MustCompile(`^[A-F0-9]+-[0-9]{3}$`)
	for i := 0; i < 40; i++ {
		data, err := Generate(schema, r, query, options)
		if err != nil {
			t.Fatal(err)
		}
		list := data["values"].([]any)
		if len(list) != 2 {
			t.Fatal(list)
		}
		for _, v := range list {
			row := v.(map[string]any)
			if !id.MatchString(row["key"].(string)) || row["name"] != "" || row["flag"] != false || row["amount"] != json.Number("1.15") || row["n"].(int32) < -3 || row["n"].(int32) > 0 {
				t.Fatal(row)
			}
		}
	}
	empty, err := CompileGeneration([]byte(`{"listSize":0}`))
	if err != nil {
		t.Fatal(err)
	}
	data, err := Generate(schema, r, query, empty)
	if err != nil || len(data["values"].([]any)) != 0 {
		t.Fatal(data, err)
	}
	for _, raw := range []string{`{"string":{"maxLength":0}}`, `{"id":{"minLength":4,"maxLength":4}}`, `{"float":{"max":-2.45,"scale":2}}`, `{"int":{"min":-2147483648,"max":2147483647}}`} {
		cfg, err := CompileGeneration([]byte(raw))
		if err != nil {
			t.Fatal(raw, err)
		}
		switch {
		case strings.Contains(raw, "maxLength\":0"):
			if cfg.text() != "" {
				t.Fatal(raw)
			}
		case strings.Contains(raw, "minLength"):
			if len(cfg.id()) != 4 {
				t.Fatal(raw)
			}
		case strings.Contains(raw, "float"):
			v, _ := cfg.modelFloat().Float64()
			if v > -2.45 {
				t.Fatal(raw, v)
			}
		default:
			_ = cfg.modelInt()
		}
	}
}

func TestRejectInvalidGenerationSettings(t *testing.T) {
	for _, raw := range []string{"", "null", "{} {}", "[]", `{"unknown":1}`, `{"listSize":-1}`, `{"boolean":"false"}`,
		`{"float":{"min":1.001,"max":1.009,"scale":2}}`, `{"float":{"min":1e999999}}`, `{"float":{"max":1e-9999999}}`,
		`{"int":{"max":2147483648}}`, `{"int":{"min":3,"max":1}}`,
		`{"id":{"fixed":"x","pattern":"."}}`, `{"id":{"pattern":"["}}`, `{"string":{"minLength":9,"maxLength":8}}`,
		`{"string":{"pattern":"((((a*)*)*)*)*"}}`, `{"string":{"pattern":"a^b"}}`,
	} {
		if _, err := CompileGeneration([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestGeneratedIntWithOnlyUpperBound(t *testing.T) {
	schema, err := CompileSchema("type Query { values: [Int!]! }")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		bounds   string
		min, max int32
	}{
		{`{"max":-10}`, -2147483648, -10},
		{`{"max":0}`, -2147483648, 0},
		{`{"max":-2147483648}`, -2147483648, -2147483648},
		{`{"min":-10,"max":-10}`, -10, -10},
		{`{"max":100}`, 0, 100},
	} {
		cfg, err := CompileGeneration([]byte(`{"listSize":64,"int":` + tc.bounds + `}`))
		if err != nil {
			t.Fatal(err)
		}
		result, err := Generate(schema, httptest.NewRequest("POST", "/", nil), []byte(`{"query":"{values}"}`), cfg)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[int32]bool{}
		for _, v := range result["values"].([]any) {
			n := v.(int32)
			if n < tc.min || n > tc.max {
				t.Errorf("%s generated out-of-range %d", tc.bounds, n)
			}
			seen[n] = true
		}
		if tc.min != tc.max && len(seen) < 2 {
			t.Errorf("%s produced a constant %v", tc.bounds, seen)
		}
	}
}
