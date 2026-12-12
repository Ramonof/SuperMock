package app

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	grpcapi "SuperStub/internal/services/grpc"
	"SuperStub/internal/storage/postgresql"
	"github.com/gorilla/mux"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	pb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
)

func TestRecordGRPCIntoProjectAndReplayOffline(t *testing.T) {
	t.Run("response", func(t *testing.T) { recordAndReplay(t, false) })
	t.Run("error", func(t *testing.T) { recordAndReplay(t, true) })
}
func recordAndReplay(t *testing.T, recordError bool) {
	dsn := os.Getenv("SUPERMOCK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUPERMOCK_TEST_DATABASE_URL for the project replay test")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("record_grpc_%d", time.Now().UnixNano())
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP SCHEMA " + schema + " CASCADE")
	if strings.Contains(dsn, "://") {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		dsn = u.String()
	} else {
		dsn += " search_path=" + schema
	}
	const source = `syntax="proto3"; package grpc.health.v1;
	message HealthCheckRequest { string service=1; }
	message HealthCheckResponse {enum ServingStatus {UNKNOWN=0;SERVING=1;NOT_SERVING=2;} ServingStatus status=1;}
	service Health {rpc Check(HealthCheckRequest) returns (HealthCheckResponse);}`
	for _, q := range []string{
		"CREATE TABLE " + schema + ".grpc_protos(id serial primary key, service_name text,project_id int,created_at timestamptz default now(),proto_file text)",
		"CREATE TABLE " + schema + ".grpc_stubs(id serial primary key,name text,project_id int, created_at timestamptz,path text,response_body text,status_code smallint default 0,status_reason text default '',request_matcher jsonb)",
	} {
		if _, err := admin.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := admin.Exec("INSERT INTO "+schema+".grpc_protos(service_name,project_id,proto_file) VALUES ('grpc.health.v1',7,$1)", source); err != nil {
		t.Fatal(err)
	}
	store, err := postgresql.New(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	mgmt := grpcapi.New(nil, store, store, store, store, store)
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/projects/{project_id}/grpc/stub", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer project-token" {
			http.Error(w, "missing token", 401)
			return
		}
		mgmt.CreateGrpcStub(w, r)
	}).Methods("POST")
	api := httptest.NewServer(router)
	defer api.Close()
	listen := func() net.Listener {
		t.Helper()
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	origin := listen()
	up := grpc.NewServer()
	healthService := health.NewServer()
	healthService.SetServingStatus("orders", pb.HealthCheckResponse_SERVING)
	pb.RegisterHealthServer(up, healthService)
	go up.Serve(origin)
	defer up.Stop()
	dir := t.TempDir()
	dsc, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{protodesc.ToFileDescriptorProto(pb.File_grpc_health_v1_health_proto)}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "grpc.dsc"), dsc, 0600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "record.yaml")
	if err := os.WriteFile(config, []byte(fmt.Sprintf("api: %s\nservices:\n  orders: {type: gRPC, target: 'http://%s', path: '.', project: 7}\n", api.URL, origin.Addr())), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	bin := filepath.Join(dir, "record.exe")
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", bin, "./record").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	t.Setenv("SUPERMOCK_TOKEN", "project-token")
	cmd := exec.CommandContext(ctx, bin, "many", "-config", config)
	var diag bytes.Buffer
	cmd.Stderr = &diag
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
		if t.Failed() {
			t.Log(diag.String())
		}
	}()
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	addr, ok := strings.CutPrefix(strings.TrimSpace(line), "Recording orders at grpc://")
	if !ok {
		t.Fatal(line)
	}
	client := func(addr string) pb.HealthClient {
		t.Helper()
		conn, err := grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		return pb.NewHealthClient(conn)
	}
	req := &pb.HealthCheckRequest{Service: "orders"}
	proxy := client(addr)
	if recordError {
		req.Service = "missing-service"
		var trailers metadata.MD
		_, err := proxy.Check(ctx, req, grpc.Trailer(&trailers))
		if status.Code(err) != codes.NotFound || strings.Join(trailers.Get("x-supermock-recording"), ",") != "created" {
			t.Fatal(err, trailers)
		}
		wantReason := status.Convert(err).Message()
		okRequest := &pb.HealthCheckRequest{Service: "orders"}
		good, err := proxy.Check(ctx, okRequest, grpc.Trailer(&trailers))
		if err != nil || good.GetStatus() != pb.HealthCheckResponse_SERVING || strings.Join(trailers.Get("x-supermock-recording"), ",") != "created" {
			t.Fatal(good, err, trailers)
		}
		up.Stop()
		replay := listen()
		srv := serveGrpcOn(replay, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
		defer srv.Stop()
		replayClient := client(replay.Addr().String())
		replayCtx := metadata.AppendToOutgoingContext(ctx, "x-project-id", "7")
		good, err = replayClient.Check(replayCtx, okRequest)
		if err != nil || good.GetStatus() != pb.HealthCheckResponse_SERVING {
			t.Fatal(good, err)
		}
		_, err = replayClient.Check(replayCtx, req)
		if status.Code(err) != codes.NotFound || status.Convert(err).Message() != wantReason {
			t.Fatal("offline error replay", err)
		}
		_, err = replayClient.Check(replayCtx, &pb.HealthCheckRequest{Service: "never-recorded"})
		if status.Code(err) != codes.NotFound || status.Convert(err).Message() == wantReason {
			t.Fatal("unrecorded message", err)
		}
		return
	}
	for i, want := range []string{"created", "conflict"} {
		status := pb.HealthCheckResponse_SERVING
		if i == 1 {
			status = pb.HealthCheckResponse_NOT_SERVING
			healthService.SetServingStatus("orders", status)
		}
		var trailers metadata.MD
		resp, err := proxy.Check(ctx, req, grpc.Trailer(&trailers))
		if err != nil || resp.GetStatus() != status || strings.Join(trailers.Get("x-supermock-recording"), ",") != want {
			t.Fatal(resp, trailers, err)
		}
	}
	up.Stop()
	replay := listen()
	srv := serveGrpcOn(replay, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer srv.Stop()
	resp, err := client(replay.Addr().String()).Check(metadata.AppendToOutgoingContext(ctx, "x-project-id", "7"), req)
	if err != nil || resp.GetStatus() != pb.HealthCheckResponse_SERVING {
		t.Fatal("offline replay", resp, err)
	}
	stub, err := store.GetGrpcStubByFullPath(ctx, 7, "grpc.health.v1.Health.Check")
	if err != nil {
		t.Fatal(err)
	}
	stub.ProjectId, stub.StatusCode, stub.StatusReason = 7, int(codes.Unavailable), "maintenance"
	stub.RequestMatcher = nil
	if _, err := store.UpdateGrpcStub(ctx, stub); err != nil {
		t.Fatal(err)
	}
	_, err = client(replay.Addr().String()).Check(metadata.AppendToOutgoingContext(ctx, "x-project-id", "7"), req)
	if status.Code(err) != codes.Unavailable || status.Convert(err).Message() != "maintenance" {
		t.Fatal(err)
	}
	create := func(name, rule string, want int) {
		t.Helper()
		data := fmt.Sprintf(`{"name":%q,"path":"grpc.health.v1.Health.Check","request_matcher":%s,"status_code":5,"status_reason":%q}`, name, rule, name)
		r, err := http.NewRequestWithContext(ctx, "POST", api.URL+"/api/v1/projects/7/grpc/stub", strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer project-token")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			msg, _ := io.ReadAll(res.Body)
			t.Fatalf("%s got %d: %s", name, res.StatusCode, msg)
		}
	}
	create("orders only", `{"equalToJson":{"service":"orders"}}`, 200)
	create("same rule", `{"equalToJson":"{ \"service\" : \"orders\" }"}`, 409)
	create("named services", `{"matchesJsonPath":"$.service"}`, 200)
	create("invalid", `{"contains":"orders"}`, 400)
	replayClient := client(replay.Addr().String())
	call := metadata.AppendToOutgoingContext(ctx, "x-project-id", "7")
	for service, reason := range map[string]string{"orders": "orders only", "catalog": "named services", "": "maintenance"} {
		_, err := replayClient.Check(call, &pb.HealthCheckRequest{Service: service})
		if status.Convert(err).Message() != reason {
			t.Fatalf("%q got %v, want %q", service, err, reason)
		}
	}
	if err := json.Unmarshal([]byte(`{"equalToJson":{"service":"maintenance"}}`), &stub.RequestMatcher); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpdateGrpcStub(ctx, stub); err != nil {
		t.Fatal(err)
	}
	_, err = replayClient.Check(call, &pb.HealthCheckRequest{})
	if status.Code(err) != codes.NotFound || status.Convert(err).Message() != "no gRPC stub matched this request" {
		t.Fatal(err)
	}
}
