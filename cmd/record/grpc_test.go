package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"testing"
	"time"

	"SuperStub/internal/domain/models"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	pb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
)

func TestGRPCRecorderMetadataTLSAndDestinations(t *testing.T) {
	cert := httptest.NewTLSServer(nil)
	defer cert.Close()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ca.pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	dsc, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{protodesc.ToFileDescriptorProto(pb.File_grpc_health_v1_health_proto)}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "api.dsc"), dsc, 0600); err != nil {
		t.Fatal(err)
	}
	origin, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	up := grpc.NewServer(grpc.Creds(credentials.NewTLS(&tls.Config{Certificates: cert.TLS.Certificates})), grpc.UnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		if len(md.Get("authorization")) != 0 || len(md.Get("cookie")) != 0 || !slices.Equal(md.Get("trace-bin"), []string{"\x00\xff"}) {
			return nil, status.Error(codes.InvalidArgument, "metadata")
		}
		if req.(*pb.HealthCheckRequest).Service == "empty-reason" {
			return nil, status.Error(codes.Unavailable, "")
		}
		grpc.SetHeader(ctx, metadata.Pairs("x-region", "test"))
		grpc.SetTrailer(ctx, metadata.Pairs("receipt-bin", "\x00\xab"))
		return handler(ctx, req)
	}))
	pb.RegisterHealthServer(up, health.NewServer())
	go up.Serve(origin)
	defer up.Stop()
	for _, mode := range []string{"immediate", "batched", "forward", "offline"} {
		t.Run(mode, func(t *testing.T) {
			cfg := filepath.Join(dir, mode+".yaml")
			out := filepath.Join(dir, mode)
			manifest := fmt.Sprintf("services:\n  health: {type: grpc, descriptor: api.dsc, target: 'https://%s', ca: ca.pem, out: %s}\n  other: {target: 'https://example.test', out: other}\n", origin.Addr(), mode)
			if err := os.WriteFile(cfg, []byte(manifest), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"many", "-config", cfg}
			switch mode {
			case "batched":
				args = append(args, "-max-batch-requests", "5")
			case "forward":
				args = append(args, "-include-services", "other")
			}
			services, err := parseServices(args, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			server, err := services[0].prepare(io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			defer server.close()
			l, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			ctx, stop := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() { done <- server.serve(ctx, l) }()
			defer func() {
				stop()
				if err := <-done; err != nil {
					t.Error(err)
				}
			}()
			conn, err := grpc.NewClient("passthrough:///"+l.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			call, cancel := context.WithTimeout(metadata.AppendToOutgoingContext(ctx, "trace-bin", "\x00\xff", "authorization", "private", "cookie", "private"), 5*time.Second)
			defer cancel()
			client := pb.NewHealthClient(conn)
			if mode == "offline" {
				up.Stop()
				_, err := client.Check(call, &pb.HealthCheckRequest{})
				files, readErr := os.ReadDir(out)
				if status.Code(err) != codes.Unavailable || readErr != nil || len(files) != 0 {
					t.Fatal("transport failure recorded", err, files, readErr)
				}
				return
			}
			var h, tr metadata.MD
			_, err = client.Check(call, &pb.HealthCheckRequest{Service: "empty-reason"}, grpc.Trailer(&tr))
			emptyDisposition := "skipped"
			if mode == "forward" {
				emptyDisposition = "forwarded"
			}
			if status.Code(err) != codes.Unavailable || status.Convert(err).Message() != "" || !slices.Equal(tr.Get("x-supermock-recording"), []string{emptyDisposition}) {
				t.Fatal("empty reason", err, tr)
			}
			want := map[string]string{"immediate": "created", "batched": "accepted", "forward": "forwarded"}[mode]
			_, err = client.Check(call, &pb.HealthCheckRequest{Service: "absent"}, grpc.Header(&h), grpc.Trailer(&tr))
			if status.Code(err) != codes.NotFound || !slices.Equal(tr.Get("x-supermock-recording"), []string{want}) || !slices.Equal(h.Get("x-region"), []string{"test"}) || !slices.Equal(tr.Get("receipt-bin"), []string{"\x00\xab"}) {
				t.Fatal(err, h, tr)
			}
			_, err = client.Check(call, &pb.HealthCheckRequest{}, grpc.Trailer(&tr))

			if err != nil || !slices.Equal(tr.Get("x-supermock-recording"), []string{want}) {
				t.Fatal(err, tr)
			}
			stream, err := client.Watch(call, &pb.HealthCheckRequest{})
			if err == nil {
				_, err = stream.Recv()
			}
			if status.Code(err) != codes.Unimplemented {
				t.Fatal(err)
			}
			if mode == "forward" {
				if _, err := os.Stat(out); !os.IsNotExist(err) {
					t.Fatal("forward-only opened destination", err)
				}
				return
			}
			if server.flush != nil {
				files, err := os.ReadDir(out)
				if err != nil || len(files) != 0 {
					t.Fatal(files, err)
				}
				if err := server.flush(call); err != nil {
					t.Fatal(err)
				}
			}
			files, err := filepath.Glob(filepath.Join(out, "*.json"))
			if err != nil || len(files) != 2 {
				t.Fatal(files, err)
			}
			results := map[bool]bool{}
			absent := models.NewRequestBody([]byte(`{"service":"absent"}`), "application/json")
			empty := models.NewRequestBody([]byte(`{}`), "application/json")
			for _, file := range files {
				data, err := os.ReadFile(file)
				var stub grpcRecording
				if err != nil || json.Unmarshal(data, &stub) != nil || stub.RequestMatcher == nil || stub.Path != "grpc.health.v1.Health.Check" {
					t.Fatal(file, string(data), err)
				}
				failed := stub.StatusCode != 0
				if stub.RequestMatcher.Matches(absent) != failed || stub.RequestMatcher.Matches(empty) == failed {
					t.Fatal("incorrect request matcher", string(data))
				}
				if failed && (stub.StatusCode != int(codes.NotFound) || stub.StatusReason != "unknown service") || !failed && !strings.Contains(stub.ResponseBody, "SERVING") {
					t.Fatal(string(data))
				}
				results[failed] = true
			}
			if len(results) != 2 {
				t.Fatal(results)
			}
		})
	}
}

func TestGRPCRecorderRejectsInvalidManifestAndDescriptor(t *testing.T) {
	for _, entry := range []string{"type: grpc", "type: grpc, path: a, descriptor: b", "type: http, descriptor: b", "type: unknown"} {
		cfg := writeManifest(t, "services: {a: {target: 'http://localhost', out: a, "+entry+"}}")
		if _, err := parseServices([]string{"many", "-config", cfg}, io.Discard); err == nil {
			t.Fatal(entry)
		}
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "grpc.dsc")
	if err := os.WriteFile(file, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadGRPCSchema(file); err == nil {
		t.Fatal("accepted invalid descriptor")
	}
}
