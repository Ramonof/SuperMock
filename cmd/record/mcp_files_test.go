package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"SuperStub/internal/grpcschema"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	pb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
)

func TestMCPExchangeDirectory(t *testing.T) {
	dir := t.TempDir()
	noAccess := func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected API request", r.URL) }
	for _, flags := range [][]string{nil, {"--file-dir=" + dir, "--read-only"}} {
		s := connectMCP(t, noAccess, flags...)
		for _, tool := range []string{"push", "pull"} {
			if _, err := s.CallTool(s.ctx, &mcp.CallToolParams{Name: tool, Arguments: map[string]any{}}); err == nil {
				t.Fatal("unexpected file tool", tool)
			}
		}
	}
	s := connectMCP(t, noAccess, "--file-dir="+dir)
	for _, file := range []string{".env", "../other.json", "nested/a.json", `..\other.json`, "a:stream.json", "token.txt", ".hidden.json", filepath.Join(dir, "in.json")} {
		for _, tool := range []string{"push", "pull"} {
			s.call(tool, map[string]any{"type": "stub_mappings", "mockApiId": "2", "filePath": file}, true)
		}
	}
	if _, err := newMCPServer([]string{"--file-dir=" + filepath.Join(dir, "unknown")}, io.Discard); err == nil {
		t.Fatal("missing directory accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.pb"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	s.call("push", map[string]any{"type": "grpc_descriptor", "mockApiId": "2", "filePath": "bad.pb"}, true)
	if err := os.Symlink(filepath.Join(dir, "bad.pb"), filepath.Join(dir, "link.graphql")); err == nil {
		s.call("push", map[string]any{"type": "graphql_schema", "mockApiId": "2", "filePath": "link.graphql"}, true)
	}
}

func TestMCPMappingFileTransfer(t *testing.T) {
	dir := t.TempDir()
	source := []byte("mappings:\n  - request: {method: GET, urlPath: /hi}\n    response: {status: 200}\n")
	if err := os.WriteFile(filepath.Join(dir, "in.yaml"), source, 0600); err != nil {
		t.Fatal(err)
	}
	const bundle = `{"mappings":[{"request":{"method":"GET","urlPath":"/hi"},"response":{"status":200}}]}`
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/projects/2/wiremock" {
			t.Error(r.URL)
		}
		switch r.Method {
		case "POST":
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != bundle {
				t.Error(string(body), err)
			}
			io.WriteString(w, `{"imported":1}`)
		case "GET":
			io.WriteString(w, bundle)
		default:
			t.Error(r.Method)
		}
	}, "--file-dir="+dir)
	in := map[string]any{"type": "stub_mappings", "mockApiId": "2", "filePath": "in.yaml"}
	if got := s.call("push", in, false); got != `{"imported":1}` {
		t.Fatal(got)
	}
	s.call("pull", in, true)
	if data, err := os.ReadFile(filepath.Join(dir, "in.yaml")); err != nil || !bytes.Equal(data, source) {
		t.Fatal(err)
	}
	in["filePath"] = "out.json"
	s.call("pull", in, false)
	if data, err := os.ReadFile(filepath.Join(dir, "out.json")); err != nil || string(data) != bundle {
		t.Fatal(err, string(data))
	}
}

func checkMCPFiles(t *testing.T, api string) {
	t.Helper()
	dir := t.TempDir()
	s := openMCPSession(t, api, "--file-dir="+dir)
	descriptor, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{protodesc.ToFileDescriptorProto(pb.File_grpc_health_v1_health_proto)}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		kind, name string
		data       []byte
	}{
		{"stub_mappings", "mappings.json", []byte(`{"request":{"method":"GET","urlPath":"/from-file"},"response":{"status":200}}`)},
		{"openapi_description", "shop.yaml", []byte("openapi: 3.0.0\ninfo: {title: Test, version: '1'}\npaths: {}\n")},
		{"graphql_schema", "shop.graphql", []byte("type Query { greet: String }\n")},
		{"grpc_descriptor", "health.dsc", descriptor},
	} {
		var project mockAPI
		got := s.call("create_mock_api", map[string]any{"name": "files-" + uuid.NewString()}, false)
		if json.Unmarshal([]byte(got), &project) != nil || project.ID == "" {
			t.Fatal(got)
		}
		if err := os.WriteFile(filepath.Join(dir, tc.name), tc.data, 0600); err != nil {
			t.Fatal(err)
		}
		in := map[string]any{"mockApiId": project.ID, "filePath": tc.name, "type": tc.kind}
		s.call("push", in, false)
		in["filePath"] = "download-" + tc.name
		got = s.call("pull", in, false)
		var reply map[string]string
		if err := json.Unmarshal([]byte(got), &reply); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "download-"+tc.name))
		if err != nil {
			t.Fatal(err)
		}
		if tc.kind == "grpc_descriptor" {
			if _, err := grpcschema.Parse(data); err != nil || base64.StdEncoding.EncodeToString(data) != reply["contentBase64"] {
				t.Fatal(err)
			}
		} else if string(data) != reply["content"] || tc.kind == "stub_mappings" && !strings.Contains(string(data), "/from-file") || tc.kind != "stub_mappings" && !bytes.Equal(data, tc.data) {
			t.Fatal(tc.kind, string(data))
		}
	}
}
