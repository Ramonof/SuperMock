package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestNumberFormatCloudExamples(t *testing.T) {
	tests := []struct{ expr, want string }{
		{"123.4567 'currency' 'en_GB'", "£123.46"},
		{"123.4567 'percent' 'en_GB'", "12,346%"},
		{"123.4567 '###.000000' 'en_GB'", "123.456700"},
		{"1234.567 maximumIntegerDigits=3 minimumFractionDigits=6", "234.567000"},
		{"12345.678 groupingUsed=false", "12345.678"},
		{"1.239 maximumFractionDigits=2 roundingMode='down'", "1.23"},
		{"9007199254740993 'integer'", "9,007,199,254,740,993"},
		{"-2.5 format='000' roundingMode='half_even'", "-002"},
		{"12345.678 'currency' 'ja_JP'", "￥12,346"},
		{"1234.5 'currency' 'de_DE'", "1.234,50\u00a0€"},
		{"12.5 format='percent' locale='fr_FR'", "1\u202f250\u00a0%"},
		{"12345.60 '##0.##E0'", "12.346E3"},
		{"0.001234 '0.00E00'", "1.23E-03"},
		{"-1234.5 \"'cost' #,##0.00;('cost' #,##0.00)\"", "(cost 1,234.50)"},
		{"0.25 '0.00‰'", "250.00‰"},
		{"2 locale='th-TH-u-nu-thai-x-lvariant-TH'", "๒"},
	}
	for _, tc := range tests {
		r := templateRenderer{}
		got, err := r.render("{{{numberFormat "+tc.expr+"}}}", maxTemplateOutput)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q, want %q, err=%v", tc.expr, got, tc.want, err)
		}
	}
}

func TestNumberFormatRoundingModes(t *testing.T) {
	for _, tc := range []struct{ mode, pos, neg string }{
		{"up", "3", "-3"}, {"down", "2", "-2"}, {"ceiling", "3", "-2"}, {"floor", "2", "-3"},
		{"half_up", "3", "-3"}, {"half_down", "2", "-2"}, {"half_even", "2", "-2"},
	} {
		r := templateRenderer{}
		got, err := r.render("{{numberFormat 2.5 'integer' roundingMode='"+tc.mode+"'}}/{{numberFormat -2.5 'integer' roundingMode='"+tc.mode+"'}}", 100)
		if err != nil || got != tc.pos+"/"+tc.neg {
			t.Error(tc, got, err)
		}
	}
	for _, input := range []string{"", "1 2 3 4", "1 '0.0.0'", "1 '0.0#0'", "1 '0E'", "1 '0%%'", "1 roundingMode='maybe'", "1 maximumFractionDigits=99999", "1 groupingUsed='maybe'", "1 unexpected=true"} {
		if ValidateMessageTemplate("{{numberFormat "+input+"}}") == nil {
			t.Errorf("accepted %q", input)
		}
	}
}

func TestNumberFormatImportedStubUsesRequestAndReturnsText(t *testing.T) {
	var m wireMapping
	err := json.Unmarshal([]byte(`{"name":"Invoice","request":{"method":"POST","urlPath":"/invoice"},"response":{"transformers":["response-template"],"body":"{{toJson (numberFormat (jsonPath request.body '$.amount') 'currency' request.query.locale.first)}}","headers":{"X-Price":"{{numberFormat (math 1 '+' 2.5) minimumFractionDigits=2}}"}}}`), &m)
	if err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	srv := newTestService(&testStore{stubs: []models.RestStub{stub}})
	req := httptest.NewRequest("POST", "/projects/1/invoice?locale=de_DE", strings.NewReader(`{"amount":1234.5}`))
	w := httptest.NewRecorder()
	srv.ServeStub(w, req)
	var price string
	if err := json.Unmarshal(w.Body.Bytes(), &price); err != nil || w.Code != 200 || price != "1.234,50\u00a0€" || w.Header().Get("X-Price") != "3.50" {
		t.Fatal(w.Code, w.Body.String(), w.Header(), err)
	}
}
