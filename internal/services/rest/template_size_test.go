package rest

import (
	"net/http/httptest"
	"testing"
)

func TestSizeOfRequestValues(t *testing.T) {
	req := httptest.NewRequest("POST", "/sizes?tag=one&tag=two", nil)
	req.Header.Set("X-Text", "猫🚲")
	got, err := RenderMessageTemplate(`{"tags":{{size request.query.tag}},"text":{{size request.headers.X-Text.first}},"keys":{{size (jsonPath request.body '$')}},"items":{{size (jsonPath request.body '$.list')}},"empty":{{size (array)}},"unsupported":{{size true}}}`, req, []byte(`{"list":[1,null,2],"other":false}`))
	if err != nil || string(got) != `{"tags":2,"text":3,"keys":2,"items":3,"empty":0,"unsupported":null}` {
		t.Fatal(string(got), err)
	}
}

func TestSizeInConditionsAndArrayEdits(t *testing.T) {
	r := templateRenderer{}
	got, err := r.render(`{{#if (gt (size 'ab') 1)}}{{arrayJoin '' (arrayAdd (array 'a' 'c') 'b' position=(size 'x'))}}{{/if}}/{{#if (size '')}}bad{{else}}empty{{/if}}`, 128)
	if err != nil || got != "abc/empty" {
		t.Fatal(got, err)
	}
	for _, source := range []string{`{{size}}`, `{{size 'x' 'y'}}`, `{{size value='x'}}`} {
		if err := ValidateMessageTemplate(source); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
}
