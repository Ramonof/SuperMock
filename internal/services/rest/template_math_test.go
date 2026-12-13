package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestMathProducesTypedDecimals(t *testing.T) {
	req := httptest.NewRequest("POST", "/?op=%2B", nil)
	tests := []struct{ expression, want string }{
		{`math '0.1' request.query.op.first 0.2`, "0.3"},
		{`math 9007199254740992 '+' 1`, "9007199254740993"},
		{`math (jsonPath request.body '$.n') '-' 0.25`, "6.25"},
		{`math (math 4 '*' 3) '/' 8`, "1.5"},
		{`math '-7.5' '%' 2`, "-1.5"},
	}
	for _, tt := range tests {
		data, err := RenderMessageTemplate("{{"+tt.expression+"}}", req, []byte(`{"n":6.5}`))
		if err != nil {
			t.Fatal(tt.expression, err)
		}
		var n any
		dec := json.NewDecoder(strings.NewReader(string(data)))
		dec.UseNumber()
		if err := dec.Decode(&n); err != nil {
			t.Fatal(err)
		}
		number, ok := n.(json.Number)
		if !ok {
			t.Fatalf("expected a number, got %T", n)
		}
		if cmp, err := models.CompareJSONNumbers(number, json.Number(tt.want)); err != nil || cmp != 0 {
			t.Fatal(tt.expression, number, tt.want, err)
		}
	}
}

func TestMathStateCounterAndRollback(t *testing.T) {
	var stub models.RestStub
	if err := json.Unmarshal([]byte(`{"name":"counter","path":"/counter","method":"POST","type":"template","response_body":"{{state 'count'}}","request_conditions":{"stateOperations":[{"operation":"SET","key":"count","value":"{{math previousValue request.query.op.first request.body}}"}]}}`), &stub); err != nil {
		t.Fatal(err)
	}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	store := &stateTestStore{testStore: &testStore{stubs: []models.RestStub{stub}}}
	svc := New(nil, store, store, store, store)
	for _, c := range []struct {
		op, operand, want string
		status            int
	}{
		{"%2B", "1", "1", 200}, {"%2B", "2", "3", 200}, {"/", "0", "3", 500}, {"%25", "0", "3", 500}, {"*", "NaN", "3", 500},
	} {
		w := httptest.NewRecorder()
		svc.ServeStub(w, httptest.NewRequest("POST", "/projects/1/counter?op="+c.op, strings.NewReader(c.operand)))
		if w.Code != c.status || store.state[[2]string{"", "count"}] != c.want {
			t.Fatal(w.Code, w.Body.String(), store.state)
		}
	}
	for _, source := range []string{`{{math 1 '+'}}`, `{{math 2 '^' 3}}`, `{{math 1 '+' 2 lower=0}}`} {
		if ValidateMessageTemplate(source) == nil {
			t.Fatal(source)
		}
	}
}
