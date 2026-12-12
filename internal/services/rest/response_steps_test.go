package rest

import (
	"SuperStub/internal/domain/models"
	"testing"
)

func TestValidateMergedResponseSteps(t *testing.T) {
	base := models.RestStub{Name: "routes", Path: "/items", Method: "GET", Type: "json", ResponseBody: "{}", ResponseDelayMs: 90}
	for _, tc := range []struct {
		steps string
		valid bool
	}{
		{`[{},{"type":"text","response_body":"","response_delay_ms":0}]`, true},
		{`[{"response_body":"not json"}]`, false},
		{`[{"type":"base64"}]`, false},
		{`[{"type":"other"}]`, false},
		{`[{"response_headers":"{\"X-Bad\":\"a\\nb\"}"}]`, false},
		{`[null]`, false},
	} {
		base.ResponseSequence = tc.steps
		if err := validateRestStub(base); (err == nil) != tc.valid {
			t.Errorf("%s: %v", tc.steps, err)
		}
	}
}
func TestResponseStepsDistinguishEmptyFromOmitted(t *testing.T) {
	base := models.RestStub{ID: 7, ProjectId: 1, Type: "text", ResponseBody: "base", ResponseDelayMs: 90}
	steps, err := models.ParseResponseSteps(`[{},{"response_body":"","response_delay_ms":0}]`)
	if err != nil {
		t.Fatal(err)
	}
	if got := steps[0].Apply(base); got != base {
		t.Fatal(got)
	}
	got := steps[1].Apply(base)
	if got.ResponseDelayMs != 0 || got.ResponseBody != "" || got.ID != 7 || got.Type != "text" {
		t.Fatal(got)
	}
}
