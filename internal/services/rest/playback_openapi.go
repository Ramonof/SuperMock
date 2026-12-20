package rest

import (
	"context"
	"errors"
	"net/http"
)

// PlaybackOpenAPI is compiled once per local document snapshot. The warning
// sink is given only the direction, never headers, payloads or validation text.
type PlaybackOpenAPI struct{ contract cachedContract }

func NewPlaybackOpenAPI(data []byte, mode string, warn func(string)) (*PlaybackOpenAPI, error) {
	if mode != "soft" && mode != "hard" {
		return nil, errors.New("expected soft or hard OpenAPI validation")
	}
	router, err := compileContract(context.Background(), string(data), true)
	if err != nil {
		return nil, err
	}
	return &PlaybackOpenAPI{contract: cachedContract{router: router, soft: mode == "soft", validateResponses: true, warn: warn}}, nil
}

// PlaybackResponseCheck validates a rendered JVM reply before headers are
// sent. It captures the operation selected for this request across reloads.
type PlaybackResponseCheck func(status int, header http.Header, body []byte) bool

func (p *PlaybackOpenAPI) CheckRequest(w http.ResponseWriter, r *http.Request) (PlaybackResponseCheck, bool) {
	check, status := p.contract.checkRequest(w, r, r.URL.Path, r.URL.EscapedPath())
	if status != 0 || check.response == nil {
		return nil, status == 0
	}
	return func(status int, header http.Header, body []byte) bool {
		if err := validateRenderedResponse(r.Context(), check.response, status, header, body); err != nil {
			check.addIssues("response", err)
			if !check.soft {
				writeContractError(w, http.StatusInternalServerError, err)
				return false
			}
		}
		return true
	}, true
}
