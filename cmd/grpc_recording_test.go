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
	"mime/multipart"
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
		"CREATE TABLE " + schema + ".projects(id int primary key)",
		"INSERT INTO " + schema + ".projects VALUES(7),(8)",
		"CREATE TABLE " + schema + ".rest_request_logs(project_id int,method text,path text,status int,matched boolean,request_body text,request_fields jsonb)",
		"CREATE TABLE " + schema + ".project_journal_capture(project_id int,record_bodies boolean,header_names text[],query_names text[],cookie_names text[],record_url boolean,record_origin boolean,include_binary_bodies boolean)",
		"CREATE TABLE " + schema + ".grpc_protos(id serial primary key, service_name text,project_id int,created_at timestamptz default now(),proto_file text,unique(project_id,service_name))",
		"CREATE TABLE " + schema + ".grpc_stubs(id serial primary key,name text,project_id int, created_at timestamptz,path text,response_body text,status_code smallint default 0,status_reason text default '',request_matcher jsonb)",
	} {
		if _, err := admin.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, file := range []string{"40_grpc_descriptor_sets.up.sql", "41_grpc_request_journal.up.sql", "42_grpc_response_templates.up.sql", "52_grpc_descriptor_fingerprints.up.sql"} {
		migration, err := os.ReadFile(filepath.Join("../migrations", file))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(migration)); err != nil {
			t.Fatal(err)
		}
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
	router.HandleFunc("/api/v1/projects/{project_id}/grpc/descriptor-set", mgmt.UploadDescriptor).Methods("PUT")
	router.HandleFunc("/api/v1/projects/{project_id}/grpc/upload-proto", mgmt.UploadProto).Methods("POST")
	api := httptest.NewServer(router)
	defer api.Close()
	if !recordError {
		checkProjectProtoUpload(t, api.URL, source)
	}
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
	if recordError {
		checkProjectDescriptor(t, api.URL, store, db)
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
		var okCalls, matchedErrors, unmatched int
		err = db.QueryRow(`SELECT count(*) FILTER(WHERE grpc_code=0 AND matched AND grpc_stub_id IS NOT NULL),
		  count(*) FILTER(WHERE grpc_code=5 AND matched AND grpc_reason=$1),
		  count(*) FILTER(WHERE grpc_code=5 AND NOT matched AND grpc_stub_id IS NULL)
		  FROM rest_request_logs WHERE project_id=7 AND path='/grpc.health.v1.Health/Check'`, wantReason).Scan(&okCalls, &matchedErrors, &unmatched)
		if err != nil || okCalls != 1 || matchedErrors != 1 || unmatched != 1 {
			t.Fatalf("direct RPC journal: ok=%d error=%d unmatched=%d err=%v", okCalls, matchedErrors, unmatched, err)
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
	create("stock services", `{"matchesJsonSchema":{"required":["service"],"properties":{"service":{"pattern":"^stock-"}}}}`, 200)
	create("duplicate schema", `{"matchesJsonSchema":"{ \"properties\": {\"service\":{\"pattern\":\"^stock-\"}}, \"required\":[\"service\"] }","schemaVersion":"V202012"}`, 409)
	create("invalid schema", `{"matchesJsonSchema":{"type":"bad"}}`, 400)
	create("named services", `{"matchesJsonPath":"$.service"}`, 200)
	create("invalid", `{"contains":"orders"}`, 400)
	replayClient := client(replay.Addr().String())
	call := metadata.AppendToOutgoingContext(ctx, "x-project-id", "7")
	for service, reason := range map[string]string{"orders": "orders only", "stock-eu": "stock services", "catalog": "named services", "": "maintenance"} {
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

func checkProjectDescriptor(t *testing.T, api string, store *postgresql.Storage, db *sql.DB) {
	t.Helper()
	types := protodesc.ToFileDescriptorProto(pb.File_grpc_health_v1_health_proto)
	service := types.Service[0]
	types.Service = nil
	health := &descriptorpb.FileDescriptorProto{
		Name: proto.String("service.proto"), Syntax: proto.String("proto3"), Package: types.Package,
		Dependency: []string{types.GetName()}, Service: []*descriptorpb.ServiceDescriptorProto{service},
	}
	plain := &descriptorpb.FileDescriptorProto{
		Name: proto.String("plain.proto"), Syntax: proto.String("proto3"), Dependency: []string{types.GetName()},
		Service: []*descriptorpb.ServiceDescriptorProto{{Name: proto.String("Ping"), Method: service.Method[:1]}},
	}
	upload := func(project int, want int, files ...*descriptorpb.FileDescriptorProto) {
		t.Helper()
		data, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: files})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/api/v1/projects/%d/grpc/descriptor-set", api, project), bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			msg, _ := io.ReadAll(res.Body)
			t.Fatalf("upload project %d: %d %s", project, res.StatusCode, msg)
		}
	}
	upload(7, 204, health, plain, types)
	upload(8, 204, plain, types)
	upload(7, 400, health)
	if _, err := db.Exec(`INSERT INTO grpc_protos(project_id, service_name,proto_file) VALUES (7,'legacy','syntax="proto3"; package legacy; message M {}')`); err != nil {
		t.Fatal(err)
	}
	conflict := proto.Clone(plain).(*descriptorpb.FileDescriptorProto)
	conflict.Package = proto.String("legacy")
	upload(7, 409, conflict, types)
	create, err := http.NewRequest("POST", api+"/api/v1/projects/7/grpc/stub", strings.NewReader(`{"name":"Ping from descriptor","path":"Ping.Check","response_body":"{\"status\":\"SERVING\"}"}`))
	if err != nil {
		t.Fatal(err)
	}
	create.Header.Set("Authorization", "Bearer project-token")
	res, err := http.DefaultClient.Do(create)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("create: %d %s", res.StatusCode, b)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := serveGrpcOn(listener, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer server.Stop()
	conn, err := grpc.NewClient("passthrough:///"+listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var out pb.HealthCheckResponse
	call := func(ctx context.Context) error {
		return conn.Invoke(ctx, "/Ping/Check", &pb.HealthCheckRequest{}, &out)
	}
	if code := status.Code(call(ctx)); code != codes.NotFound {
		t.Fatalf("ambiguous call: %v", code)
	}
	project := metadata.AppendToOutgoingContext(ctx, "x-project-id", "7")
	if err := call(project); err != nil || out.GetStatus() != pb.HealthCheckResponse_SERVING {
		t.Fatalf("package-less imported method: %v %v", err, &out)
	}
	upload(7, 204, health, types)
	if code := status.Code(call(project)); code != codes.NotFound {
		t.Fatalf("obsolete cached service: %v", code)
	}
	if _, err := store.GetProtoByNameInProject(ctx, 8, ""); err != nil {
		t.Fatal("other project lost schema", err)
	}
	if _, err := store.GetProtoByNameInProject(ctx, 7, "legacy"); err != nil {
		t.Fatal("native proto lost", err)
	}
}

func checkProjectProtoUpload(t *testing.T, api, source string) {
	t.Helper()
	upload := func(content string, want int) {
		t.Helper()
		var data bytes.Buffer
		form := multipart.NewWriter(&data)
		file, err := form.CreateFormFile("proto", "health.proto")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, content); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		res, err := http.Post(api+"/api/v1/projects/7/grpc/upload-proto", form.FormDataContentType(), &data)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			body, _ := io.ReadAll(res.Body)
			t.Fatalf("upload: %d %s", res.StatusCode, body)
		}
		if want == 201 {
			var saved struct{ ID int }
			if err := json.NewDecoder(res.Body).Decode(&saved); err != nil || saved.ID <= 0 {
				t.Fatalf("saved: %v, %v", saved, err)
			}
		}
	}
	upload("syntax=;", 400)
	upload(source, 201)
	upload(source, 409)
}
