package rest

import (
	"SuperStub/internal/domain/models"
	"SuperStub/internal/httpdelivery"
	"context"
	"net/http"
)

func writePacedBody(ctx context.Context, w http.ResponseWriter, body []byte, d models.ChunkedDelay) {
	httpdelivery.WritePacedBody(ctx, w, body, d)
}
