package rest

import (
	"net/http"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/httpdelivery"
)

const invalidHTTPHeaders = httpdelivery.InvalidHTTPHeaders

func sendResponseFault(w *responseStatusWriter, fault models.ResponseFault) bool {
	w.noResponse = true
	w.validation.graph.capture = nil
	sent, abort := httpdelivery.SendFault(w, fault)
	if sent {
		w.noResponse = false
		w.statusCode = http.StatusOK
	}
	return abort
}
