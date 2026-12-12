package app

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type grpcJournalStore interface {
	JournalSettings(context.Context, int) (models.JournalSettings, error)
	RecordGrpcRequest(context.Context, models.RestRequestLog) error
}

type grpcJournalEntry struct {
	project, stub int
	path          string
	input         proto.Message
	encoder       protojson.MarshalOptions
}

func (j grpcJournalEntry) record(ctx context.Context, store grpcJournalStore, log *slog.Logger, rpcErr error) {
	if j.project < 1 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	code := int(status.Code(rpcErr))
	if errors.Is(rpcErr, context.Canceled) || errors.Is(rpcErr, context.DeadlineExceeded) {
		code = int(status.FromContextError(rpcErr).Code())
	}
	entry := models.RestRequestLog{ProjectID: j.project, Path: j.path, Matched: j.stub != 0, GrpcCode: &code}
	if j.stub != 0 {
		entry.GrpcStubID = &j.stub
	}
	if s, ok := status.FromError(rpcErr); ok && rpcErr != nil {
		reason := s.Message()
		if len(reason) > 4096 {
			reason = reason[:4096]
		}
		entry.GrpcReason = strings.ToValidUTF8(strings.ReplaceAll(reason, "\x00", "�"), "�")
	}
	settings, err := store.JournalSettings(ctx, j.project)
	if err != nil {
		log.Error("cannot load gRPC journal settings", "project", j.project, "error", err)
		settings = models.JournalSettings{}
	}
	if settings.RecordBodies && j.input != nil {
		if body, err := j.encoder.Marshal(j.input); err == nil && len(body) <= 1<<20 {
			value := string(body)
			entry.RequestBody = &value
		}
	}
	md, _ := metadata.FromIncomingContext(ctx)
	headers := make(http.Header)
	for _, key := range settings.HeaderNames {
		for _, value := range md.Get(key) {
			if strings.HasSuffix(strings.ToLower(key), "-bin") {
				value = base64.StdEncoding.EncodeToString([]byte(value))
			}
			headers.Add(key, value)
		}
	}
	entry.RequestFields = (models.JournalSettings{HeaderNames: settings.HeaderNames}).CaptureFields(&http.Request{Header: headers})
	if settings.RecordURL {
		if entry.RequestFields == nil {
			entry.RequestFields = &models.JournalFields{}
		}
		entry.RequestFields.URL = j.path
	}
	if !utf8.ValidString(entry.Path) || strings.ContainsRune(entry.Path, 0) {
		return
	}
	if err := store.RecordGrpcRequest(ctx, entry); err != nil {
		log.Error("cannot record gRPC request", "project", j.project, "error", err)
	}
}
