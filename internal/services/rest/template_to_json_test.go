package rest

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestToJSONTextAndRoundTrip(t *testing.T) {
	req := httptest.NewRequest("POST", "/?q=solo", nil)
	got, err := RenderMessageTemplate(`{{val (toJson (parseJson request.body)) assign='saved'}}{"text":{{saved}},"restored":{{parseJson saved}},"scalar":{{toJson request.query.q}},"missing":{{toJson null}}}`, req, []byte(`{"z":["a\"b",2],"a":false}`))
	var msg struct {
		Text, Scalar, Missing string
		Restored              struct {
			Z []json.RawMessage
			A bool
		}
	}
	want := "{\n  \"z\" : [ \"a\\\"b\", 2 ],\n  \"a\" : false\n}"
	if err != nil || json.Unmarshal(got, &msg) != nil || msg.Text != want || msg.Scalar != `"solo"` || msg.Missing != "" || len(msg.Restored.Z) != 2 || string(msg.Restored.Z[1]) != "2" {
		t.Fatal(string(got), err)
	}
}

func TestToJSONDirectResponseAndLimits(t *testing.T) {
	r := templateRenderer{}
	for source, want := range map[string]string{
		`{{toJson (array 1 2 3)}}`:      "[ 1, 2, 3 ]",
		`{{toJson 'already text'}}`:     `"already text"`,
		`{{toJson (array false null)}}`: "[ false, null ]",
	} {
		got, err := r.render(source, 128)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v", source, got, err)
		}
	}
	for _, s := range []string{`{{toJson}}`, `{{toJson 1 2}}`, `{{toJson 1 format='compact'}}`} {
		if ValidateMessageTemplate(s) == nil {
			t.Errorf("accepted %s", s)
		}
	}
	if _, err := r.render(`{{toJson '1234'}}`, 5); err == nil {
		t.Fatal("serialized text exceeded size limit")
	}
}
