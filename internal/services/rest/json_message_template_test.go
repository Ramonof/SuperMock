package rest

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestMessageTemplatePreservesJSONTypesAndEscapesStrings(t *testing.T) {
	source := `{"label":"prefix {{jsonPath request.body '$.text'}}","copy":{{{request.body}}},"id":{{jsonPath request.body '$.id'}},"values":[{{#each (jsonPath request.body '$.items') as |item|}}{{item}}{{#unless @last}},{{/unless}}{{/each}}],"missing":{{jsonPath request.body '$.absent'}}}`
	input := `{"text":"a\"b\nc & {{request.method}}","id":"9007199254740993","items":[true,2,{"hello":"world"}]}`
	raw, err := RenderMessageTemplate(source, httptest.NewRequest("POST", "/demo.API/Get", nil), []byte(input))
	if err != nil {
		t.Fatal(err)
	}
	var got, body map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(input), &body); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"label": "prefix " + body["text"].(string), "copy": body, "id": body["id"], "values": body["items"], "missing": nil}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %s", raw)
	}
}
