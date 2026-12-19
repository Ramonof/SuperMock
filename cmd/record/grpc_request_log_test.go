package main

import (
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	pb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestRequestLogGRPCRecorderAndPlayback(t *testing.T) {
	dir := t.TempDir()
	healthFixture(t, dir)
	writePlayback(t, dir, "wiremock.yaml", "services:\n  health: {type: gRPC, port: -1}\n")
	cfg, err := parsePlayback([]string{"--wiremock-dir", dir, "-v"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := preparePlayback(cfg, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	base, details := startLoggedService(t, plan.services, "Serving health")
	file := filepath.Join(dir, "recorder.yaml")
	writePlayback(t, dir, "recorder.yaml", "services:\n  proxy: {type: gRPC, descriptor: health/grpc.dsc, target: '"+strings.Replace(base, "grpc://", "http://", 1)+"', out: calls}\n")
	opts, err := parseServices([]string{"record-many", "--config", file, "--request-log-level=summary"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	proxy, summary := startLoggedService(t, opts, "Recording proxy")
	client := checkHealth(t, proxy, insecure.NewCredentials())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ctx = metadata.AppendToOutgoingContext(ctx, "x-customer", "hidden", "private-bin", "hidden")
	for _, service := range []string{"orders", "bad"} {
		result, err := client.Check(ctx, &pb.HealthCheckRequest{Service: service})
		code := "OK"
		if service == "bad" {
			code = "Unavailable"
			if status.Code(err) != codes.Unavailable || status.Convert(err).Message() != "offline" {
				t.Fatal(err)
			}
		} else if err != nil || result.Status != pb.HealthCheckResponse_SERVING {
			t.Fatal(result, err)
		}
		brief, full := requestLogLine(t, summary), requestLogLine(t, details)
		for _, line := range []string{brief, full} {
			if strings.Contains(line, "hidden") || strings.Contains(line, "offline") || !strings.Contains(line, `"status":"`+code+`"`) || !strings.Contains(line, "/grpc.health.v1.Health/Check") {
				t.Fatal(line)
			}
		}
		if strings.Contains(brief, "request_body") || strings.Contains(brief, "request_metadata") || !strings.Contains(full, `"service":"`+service+`"`) || !strings.Contains(full, `"private-bin":"[redacted]"`) {
			t.Fatal(brief, full)
		}
		if service == "orders" && (!strings.Contains(full, "SERVING") || !strings.Contains(brief, `"response_bytes":2`)) {
			t.Fatal(brief, full)
		}
	}
}

func TestRequestLogGRPCBodyProtection(t *testing.T) {
	value, err := structpb.NewStruct(map[string]any{"account": map[string]any{"password": "hidden", "id": 42}})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(logProto(value, proto.Size(value)))
	if err != nil || strings.Contains(string(data), "hidden") || !strings.Contains(string(data), "42") || !strings.Contains(string(data), redacted) {
		t.Fatal(string(data), err)
	}
	for _, s := range []string{strings.Repeat("x", logBodyLimit), strings.Repeat("\n", logBodyLimit/2)} {
		msg := &pb.HealthCheckRequest{Service: s}
		if logProto(msg, proto.Size(msg)) != omitted {
			t.Fatal("large proto or JSON expansion logged")
		}
	}
}
