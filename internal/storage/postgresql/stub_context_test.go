package postgresql

import (
	"SuperStub/internal/domain/models"
	"context"
	"errors"
	"testing"
)

func TestStubReadsRespectCancellation(t *testing.T) {
	s := auditTestStorage(t, 118)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, one := s.Stub(ctx, "1", "1")
	_, many := s.Stubs(ctx, "1")
	_, grpcOne := s.GrpcStub(ctx, "1", "1")
	_, grpcMany := s.GrpcStubs(ctx, "1")
	for name, err := range map[string]error{"REST": one, "REST list": many, "gRPC": grpcOne, "gRPC list": grpcMany} {
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s: expected cancellation, got %v", name, err)
		}
	}
	saved, err := s.SaveStub(context.Background(), models.RestStub{Name: "fresh", ProjectId: 1, Method: "GET", Path: "/fresh", Type: "text", QueryParams: "{}"})
	if err != nil || saved.CreatedAt.IsZero() {
		t.Fatalf("created_at=%v err=%v", saved.CreatedAt, err)
	}
}
