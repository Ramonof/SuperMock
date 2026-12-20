package rest

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"golang.org/x/net/http/httpguts"
)

func binaryResponse(h http.Header, body []byte) bool {
	for _, encoding := range h.Values("Content-Encoding") {
		if encoding != "" && !strings.EqualFold(encoding, "identity") {
			return true
		}
	}
	return !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0
}

func (c journalCapture) response(headers http.Header, body []byte, proxied bool) *models.JournalResponse {
	if !c.recordResponses || len(body) > maxJournalBody {
		return nil
	}
	// Preserve only representation and caching metadata. Credentials, cookies,
	// custom fields and connection-specific headers never enter the journal.
	safe := make(http.Header)
	remaining := 16 << 10
	for key, values := range recordingHeaders(headers) {
		name := http.CanonicalHeaderKey(key)
		switch name {
		case "Content-Type", "Content-Encoding", "Content-Language", "Cache-Control", "Etag", "Last-Modified", "Vary", "Retry-After":
			for _, v := range values {
				remaining -= len(name) + len(v) + 4
				if remaining < 0 || !utf8.ValidString(v) || !httpguts.ValidHeaderFieldValue(v) {
					return nil
				}
				safe.Add(name, v)
			}
		}
	}
	if !c.responseBinary && binaryResponse(safe, body) {
		return nil
	}
	return &models.JournalResponse{Body: body, Headers: safe, Proxied: proxied}
}

func (c journalCapture) recordedProxyResponse(stub models.RestStub) *models.JournalResponse {
	if !c.recordResponses {
		return nil
	}
	var headers responseHeaders
	if json.Unmarshal([]byte(stub.ResponseHeaders), &headers) != nil {
		return nil
	}
	var body []byte
	if stub.Type == "base64" {
		if !c.responseBinary {
			return nil
		}
		var err error
		body, err = base64.StdEncoding.DecodeString(stub.ResponseBody)
		if err != nil {
			return nil
		}
	} else {
		body = []byte(stub.ResponseBody)
	}
	return c.response(http.Header(headers), body, true)
}
