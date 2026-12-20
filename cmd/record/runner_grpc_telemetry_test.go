package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	pb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func TestRunnerTelemetryGRPCCalls(t *testing.T) {
	resetRunnerTelemetry(t)
	data := new(collectorData)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", data.grpcCollector(t))
	for _, signal := range []string{"TRACES", "METRICS", "LOGS"} {
		t.Setenv("OTEL_"+signal+"_EXPORTER", "otlp")
	}
	dir := t.TempDir()
	healthFixture(t, dir)
	writePlayback(t, dir, "wiremock.yaml", "services:\n  health: {type: gRPC, port: -1}\n")
	runTelemetryFixture(t, dir, true, 2, func(urls []string) {
		var target string
		for _, u := range urls {
			if strings.HasPrefix(u, "grpc://") {
				target = strings.TrimPrefix(u, "grpc://")
			}
		}
		if target == "" {
			t.Fatal(urls)
		}
		conn, err := grpc.NewClient("passthrough:///"+target, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		ctx = metadata.NewOutgoingContext(ctx, metadata.Pairs("traceparent", "00-11223344556677889900112233445566-1122334455667788-01", "authorization", "hidden-key"))
		c := pb.NewHealthClient(conn)
		if reply, err := c.Check(ctx, &pb.HealthCheckRequest{Service: "hidden-body"}); err != nil || reply.Status != pb.HealthCheckResponse_SERVING {
			t.Fatal(reply, err)
		}
		if _, err := c.Check(ctx, &pb.HealthCheckRequest{Service: "bad"}); status.Code(err) != codes.Unavailable || status.Convert(err).Message() != "offline" {
			t.Fatal(err)
		}
		if err := conn.Invoke(ctx, "/private.Service/hidden-method", &pb.HealthCheckRequest{}, &pb.HealthCheckResponse{}); status.Code(err) != codes.Unimplemented {
			t.Fatal(err)
		}
	})
	data.mu.Lock()
	defer data.mu.Unlock()
	if len(data.traces.GetResourceSpans()) != 1 || len(data.logs.GetResourceLogs()) != 1 || len(data.metrics.GetResourceMetrics()) != 1 {
		t.Fatal("missing gRPC exports")
	}
	known := "grpc.health.v1.Health/Check"
	want := map[string]string{"OK": known, "UNAVAILABLE": known, "UNIMPLEMENTED": "_OTHER"}
	spans := data.traces.ResourceSpans[0].ScopeSpans[0].Spans
	records := data.logs.ResourceLogs[0].ScopeLogs[0].LogRecords
	spanIDs := map[string][]byte{}
	for _, s := range spans {
		code := telemetryAttribute(s.Attributes, "rpc.status_code").GetStringValue()
		if want[code] == "" || s.Name != want[code] || telemetryAttribute(s.Attributes, "rpc.method").GetStringValue() != s.Name || telemetryAttribute(s.Attributes, "rpc.system.name").GetStringValue() != "grpc" || hex.EncodeToString(s.ParentSpanId) != "1122334455667788" {
			t.Fatal(s)
		}
		if (s.GetStatus().GetCode() == tracepb.Status_STATUS_CODE_ERROR) != (code != "OK") {
			t.Fatal(s)
		}
		if code != "OK" && telemetryAttribute(s.Attributes, "error.type").GetStringValue() != code {
			t.Fatal(s)
		}
		spanIDs[code] = s.SpanId
	}
	if len(spanIDs) != 3 || len(records) != 3 {
		t.Fatal(len(spanIDs), len(records))
	}
	for _, r := range records {
		code := telemetryAttribute(r.Attributes, "rpc.status_code").GetStringValue()
		if r.Body.GetStringValue() != "gRPC request completed" || len(r.SpanId) == 0 || !bytes.Equal(spanIDs[code], r.SpanId) {
			t.Fatal(r)
		}
	}
	counts := map[string]uint64{}
	for _, m := range data.metrics.ResourceMetrics[0].ScopeMetrics[0].Metrics {
		if m.Name != "rpc.server.call.duration" || m.Unit != "s" {
			continue
		}
		for _, point := range m.GetHistogram().GetDataPoints() {
			code := telemetryAttribute(point.Attributes, "rpc.status_code").GetStringValue()
			if telemetryAttribute(point.Attributes, "rpc.method").GetStringValue() != want[code] || telemetryAttribute(point.Attributes, "supermock.service").GetStringValue() != "health" {
				t.Fatal(point)
			}
			counts[code] += point.Count
		}
	}
	for code := range want {
		if counts[code] != 1 {
			t.Fatal(counts)
		}
	}
	for _, m := range []proto.Message{data.traces, data.logs, data.metrics} {
		b, err := proto.Marshal(m)
		if err != nil || bytes.Contains(b, []byte("hidden-")) || bytes.Contains(b, []byte("offline")) {
			t.Error("unexpected gRPC request details", err)
		}
	}
}
