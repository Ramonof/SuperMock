package rest

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
)

func recordExpressionOutput(r *http.Request, stubID int, output string) {
	capture, _ := r.Context().Value(journalCaptureKey{}).(journalCapture)
	trace := capture.expressions
	if trace == nil {
		return
	}
	const maxOutputs = 16
	if len(trace.Outputs) >= maxOutputs {
		trace.Omitted++
		return
	}

	const maxBytes = 4096
	var text strings.Builder
	item := models.ExpressionOutput{StubID: stubID}
	for _, ch := range output {
		// PostgreSQL jsonb cannot store a NUL character.
		if ch == 0 {
			ch = utf8.RuneError
		}
		if text.Len()+utf8.RuneLen(ch) > maxBytes {
			item.Truncated = true
			break
		}
		text.WriteRune(ch)
	}
	item.Text = text.String()
	trace.Outputs = append(trace.Outputs, item)
}
