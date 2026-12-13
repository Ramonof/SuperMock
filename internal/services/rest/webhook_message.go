package rest

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
)

const maxWebhookJournalBody = 64 << 10

func captureWebhookMessage(headers http.Header, body io.Reader, settings models.JournalSettings) models.WebhookMessage {
	var msg models.WebhookMessage
	budget := 16 << 10
	for _, name := range settings.HeaderNames {
		if strings.EqualFold(name, webhookHop) {
			continue
		}
		for _, value := range headers.Values(name) {
			size := len(name) + len(value) + 2
			if size > budget || !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
				msg.HeadersOmitted = true
				continue
			}
			if msg.Headers == nil {
				msg.Headers = make(map[string][]string)
			}
			msg.Headers[name] = append(msg.Headers[name], value)
			budget -= size
		}
	}
	raw, err := io.ReadAll(io.LimitReader(body, maxWebhookJournalBody+1))
	switch {
	case err != nil:
		msg.BodyOmitted = "read error"
	case len(raw) > maxWebhookJournalBody:
		msg.BodyOmitted = "exceeds 64 KiB"
	case utf8.Valid(raw) && bytes.IndexByte(raw, 0) < 0:
		text := string(raw)
		msg.Body = &text
	case settings.IncludeBinaryBodies:
		encoded := base64.StdEncoding.EncodeToString(raw)
		msg.Body, msg.BodyEncoding = &encoded, "base64"
	default:
		msg.BodyOmitted = "binary capture disabled"
	}
	return msg
}
