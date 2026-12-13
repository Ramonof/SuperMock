package rest

import (
	"SuperStub/internal/domain/models"
	"net/http"
	"strings"
	"testing"
)

func TestWebhookCapturedHeadersAndBodyLimits(t *testing.T) {
	cfg := models.JournalSettings{HeaderNames: []string{"X-Test", webhookHop, "X-Large"}}
	h := http.Header{"X-Test": {"a", "b"}, "Cookie": {"secret"}, webhookHop: {"1"}, "X-Large": {strings.Repeat("a", 1<<15)}}
	for _, test := range []struct {
		input              string
		binary             bool
		encoding, omission string
	}{
		{"", false, "", ""}, {strings.Repeat("x", maxWebhookJournalBody), false, "", ""},
		{strings.Repeat("x", maxWebhookJournalBody+1), true, "", "exceeds 64 KiB"},
		{"a\x00", false, "", "binary capture disabled"}, {"a\x00", true, "base64", ""},
	} {
		cfg.IncludeBinaryBodies = test.binary
		got := captureWebhookMessage(h, strings.NewReader(test.input), cfg)
		if got.BodyOmitted != test.omission || got.BodyEncoding != test.encoding || len(got.Headers) != 1 || strings.Join(got.Headers["X-Test"], ",") != "a,b" || !got.HeadersOmitted {
			t.Fatal(got)
		}
		if test.omission != "" {
			if got.Body != nil {
				t.Fatal("stored omitted body")
			}
			continue
		}
		want := test.input
		if test.binary {
			want = "YQA="
		}
		if got.Body == nil || *got.Body != want {
			t.Fatal("body mismatch")
		}
	}
}
