package app

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

type journalFixture struct {
	settings models.JournalSettings
	entries  []models.RestRequestLog
}

func (f *journalFixture) JournalSettings(ctx context.Context, id int) (models.JournalSettings, error) {
	return f.settings, ctx.Err()
}
func (f *journalFixture) RecordGrpcRequest(ctx context.Context, entry models.RestRequestLog) error {
	f.entries = append(f.entries, entry)
	return ctx.Err()
}

func TestGrpcJournalHonorsCaptureSettingsOnCanceledCalls(t *testing.T) {
	f := journalFixture{settings: models.JournalSettings{HeaderNames: []string{"Trace-Bin"}, RecordBodies: true}}
	ctx, cancel := context.WithCancel(metadata.NewIncomingContext(context.Background(), metadata.Pairs("trace-bin", "\x00\x01", "other", "private")))
	cancel()
	j := grpcJournalEntry{project: 3, path: "/pkg.Items/Get", input: wrapperspb.String("example")}
	j.record(ctx, &f, slog.Default(), context.Canceled)
	got := f.entries[0]
	if *got.GrpcCode != int(codes.Canceled) || got.Matched || got.RequestBody == nil || *got.RequestBody != `"example"` {
		t.Fatal(got)
	}
	h := got.RequestFields.Headers
	if len(h) != 1 || len(h["Trace-Bin"]) != 1 || h["Trace-Bin"][0] != "AAE=" {
		t.Fatal(h)
	}
	j.input = wrapperspb.String(strings.Repeat("x", 1<<20))
	j.record(ctx, &f, slog.Default(), nil)
	if f.entries[1].RequestBody != nil {
		t.Fatal("oversized JSON stored")
	}
	j.project = 0
	j.record(ctx, &f, slog.Default(), nil)
	if len(f.entries) != 2 {
		t.Fatal("unscoped call stored")
	}
}
