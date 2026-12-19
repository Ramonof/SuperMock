package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
)

// Only the explicit project media type can omit HTTP mappings. Ordinary
// WireMock clients retain their original body limit and strict decoding.
func readWireUpload(w http.ResponseWriter, r *http.Request, project int) ([]models.RestStub, *models.WireDocuments, bool) {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != models.WireProjectMediaType {
		return readCompleteWireBundle(w, r, project)
	}
	var upload models.WireProjectUpload
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<20))
	dec.DisallowUnknownFields()
	err := dec.Decode(&upload)
	if err == nil {
		err = dec.Decode(new(any))
		if err == nil {
			err = errors.New("unexpected trailing data")
		} else if err == io.EOF {
			err = nil
		}
	}
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "project upload exceeds 64 MiB", 413)
		} else {
			http.Error(w, "invalid project upload", 400)
		}
		return nil, nil, false
	}
	if err = grpcschema.ValidatePublication(upload.GRPC, ValidateMessageTemplate); err != nil {
		http.Error(w, err.Error(), 400)
		return nil, nil, false
	}
	if project == 0 && upload.GRPC.IfMatch != "" {
		http.Error(w, "unexpected version for new gRPC project", 400)
		return nil, nil, false
	}
	if project != 0 && (upload.GRPC.IfMatch == "" || len(upload.HTTP) == 0 && upload.GRPC.IfMatch != r.Header.Get("If-Match")) {
		http.Error(w, "supply the exported gRPC version", 428)
		return nil, nil, false
	}
	if len(upload.HTTP) == 0 {
		return nil, &models.WireDocuments{GRPC: upload.GRPC, GRPCOnly: true}, true
	}
	inner := r.WithContext(r.Context())
	inner.Body = io.NopCloser(bytes.NewReader(upload.HTTP))
	stubs, docs, ok := readCompleteWireBundle(w, inner, project)
	if !ok {
		return nil, nil, false
	}
	if docs == nil {
		docs = &models.WireDocuments{}
	}
	docs.GRPC = upload.GRPC
	return stubs, docs, true
}

func wireVersionHeaders(w http.ResponseWriter, stubs []models.RestStub, docs *models.WireDocuments) {
	if docs != nil && docs.GRPC != nil {
		w.Header().Set("X-SuperMock-GRPC-Version", docs.GRPC.SavedTag)
		if docs.GRPCOnly {
			return
		}
	}
	if _, tag, err := wireSnapshot(stubs); err == nil {
		w.Header().Set("X-SuperMock-Mappings-Version", tag)
	}
}
