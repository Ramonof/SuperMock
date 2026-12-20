package main

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	pb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
)

const healthStubs = `[
 {"id":1,"path":"grpc.health.v1.Health.Check","response_body":"{\"status\":\"SERVING\"}"},
 {"id":2,"path":"grpc.health.v1.Health.Check","request_matcher":{"equalToJson":{"service":"bad"}},"status_code":14,"status_reason":"offline"},
 {"id":4,"path":"grpc.health.v1.Health.Check","request_matcher":{"matchesJsonSchema":{"required":["service"],"properties":{"service":{"pattern":"^stock-"}}}},"response_body":"{\"status\":\"SERVICE_UNKNOWN\"}"},
 {"id":3,"path":"grpc.health.v1.Health.Check","request_matcher":{"equalToJson":{"service":"header"}},"response_template":true,"response_body":"{\"status\":\"{{request.headers.x-state}}\"}"}
]`

func healthFixture(t *testing.T, dir string) string {
	t.Helper()
	dsc, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{protodesc.ToFileDescriptorProto(pb.File_grpc_health_v1_health_proto)}})
	if err != nil {
		t.Fatal(err)
	}
	writePlayback(t, dir, "health/grpc.dsc", string(dsc))
	writePlayback(t, dir, "health/grpc-stubs.json", healthStubs)
	return string(dsc)
}

func checkHealth(t *testing.T, addr string, transport credentials.TransportCredentials) pb.HealthClient {
	t.Helper()
	_, target, ok := strings.Cut(addr, "://")
	if !ok {
		t.Fatal(addr)
	}
	conn, err := grpc.NewClient("passthrough:///"+target, grpc.WithTransportCredentials(transport))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return pb.NewHealthClient(conn)
}

func TestPlaybackGRPCWithHTTPAndReload(t *testing.T) {
	dir := t.TempDir()
	dsc := healthFixture(t, dir)
	writePlayback(t, dir, "wiremock.yaml", "services:\n  health: {type: gRPC, port: -1}\n  orders: {port: -1}\n")
	writePlayback(t, dir, "orders/stub-mappings.yaml", playbackBody("online"))
	urls := startPlayback(t, 3, "--wiremock-dir", dir, "--admin-port=-1")
	if !strings.HasPrefix(urls["health"], "grpc://") {
		t.Fatal(urls)
	}
	c := checkHealth(t, urls["health"], insecure.NewCredentials())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	call := func(service string, want pb.HealthCheckResponse_ServingStatus) {
		t.Helper()
		result, err := c.Check(metadata.AppendToOutgoingContext(ctx, "x-state", "NOT_SERVING"), &pb.HealthCheckRequest{Service: service})
		if err != nil || result.Status != want {
			t.Fatal(result, err)
		}
	}
	call("", pb.HealthCheckResponse_SERVING)
	call("header", pb.HealthCheckResponse_NOT_SERVING)
	call("stock-eu", pb.HealthCheckResponse_SERVICE_UNKNOWN)
	call("other", pb.HealthCheckResponse_SERVING)
	if _, err := c.Check(ctx, &pb.HealthCheckRequest{Service: "bad"}); status.Code(err) != codes.Unavailable || status.Convert(err).Message() != "offline" {
		t.Fatal(err)
	}
	reload := func(status int) {
		t.Helper()
		playbackRequest(t, "POST", urls["Runner admin"]+"/v1/serve/reload", "", status)
	}
	writePlayback(t, dir, "health/grpc.dsc", "broken")
	reload(500)
	call("", pb.HealthCheckResponse_SERVING)
	writePlayback(t, dir, "health/grpc.dsc", dsc)
	for _, bad := range []string{"null", "[", strings.Replace(healthStubs, "Health.Check", "Health.Watch", 1), strings.Replace(healthStubs, "SERVING", "BAD_VALUE", 1), strings.Replace(healthStubs, "^stock-", "[", 1), strings.Replace(healthStubs, "response_body", "response_typo", 1)} {
		writePlayback(t, dir, "health/grpc-stubs.json", bad)
		reload(500)
		call("", pb.HealthCheckResponse_SERVING)
	}
	writePlayback(t, dir, "health/grpc-stubs.json", strings.Replace(healthStubs, "SERVING", "NOT_SERVING", 1))
	reload(200)
	call("", pb.HealthCheckResponse_NOT_SERVING)
	writePlayback(t, dir, "health/grpc-stubs.json", "[]")
	reload(200)
	if _, err := c.Check(ctx, &pb.HealthCheckRequest{}); status.Code(err) != codes.NotFound {
		t.Fatal(err)
	}
	playbackRequest(t, "GET", urls["orders"]+"/", "", 200)
}

func TestPlaybackGRPCTLS(t *testing.T) {
	fixture := httptest.NewTLSServer(nil)
	defer fixture.Close()
	dir := t.TempDir()
	healthFixture(t, dir)
	cert := fixture.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	pair := append(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})...)
	writePlayback(t, dir, "server.pem", string(pair))
	writePlayback(t, dir, "wiremock.yaml", "services:\n  health:\n    type: gRPC\n    https: {port: -1, certificate: {pem: server.pem}}\n")
	addr := startPlayback(t, 1, "--wiremock-dir", dir)["health"]
	if !strings.HasPrefix(addr, "grpcs://") {
		t.Fatal(addr)
	}
	roots := x509.NewCertPool()
	roots.AddCert(fixture.Certificate())
	c := checkHealth(t, addr, credentials.NewClientTLSFromCert(roots, "127.0.0.1"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := c.Check(ctx, &pb.HealthCheckRequest{})
	if err != nil || got.Status != pb.HealthCheckResponse_SERVING {
		t.Fatal(got, err)
	}
}
