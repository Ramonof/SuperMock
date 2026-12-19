package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
)

func TestPullGRPCForRecorder(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "grpc-local")
	dsc, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{protodesc.ToFileDescriptorProto(pb.File_grpc_health_v1_health_proto)}})
	if err != nil {
		t.Fatal(err)
	}
	const stub = `[{"id":7,"project_id":9,"name":"ok","path":"grpc.health.v1.Health.Check","response_body":"{\"status\":\"SERVING\"}"}]`
	for _, tc := range []struct {
		name, stubs string
		descriptor  []byte
		ok          bool
	}{
		{"health", stub, dsc, true},
		{"empty", "null", nil, true},
		{"wrong project", strings.Replace(stub, `"project_id":9`, `"project_id":7`, 1), dsc, false},
		{"unknown method", strings.Replace(stub, "Health.Check", "Health.Missing", 1), dsc, false},
		{"wrong output", strings.Replace(stub, "SERVING", "UNRECOGNIZED", 1), dsc, false},
		{"missing descriptor", stub, nil, false},
		{"invalid descriptor", stub, []byte("invalid"), false},
		{"invalid list", "{}", dsc, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer grpc-local" {
					t.Error("missing authentication")
				}
				switch r.URL.Path {
				case "/api/v1/projects/9/grpc/stub":
					fmt.Fprint(w, tc.stubs)
				case "/api/v1/projects/9/grpc/descriptor-set":
					if tc.descriptor == nil {
						w.WriteHeader(204)
						return
					}
					w.Write(tc.descriptor)
				default:
					t.Error(r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			cfg := writeManifest(t, "api: "+server.URL+"\nservices: {probe: {type: gRPC, project: 7, path: checks, target: 'http://127.0.0.1:9000'}}")
			writeProfile(t, cfg, "services: {probe: {cloud_id: 9}}")
			args := []string{"--config", cfg, "--profile", "staging"}
			err := runCommand(append([]string{"mock-apis", "pull", "probe"}, args...), io.Discard, io.Discard)
			dir := filepath.Join(filepath.Dir(cfg), "checks")
			if !tc.ok {
				if err == nil {
					t.Fatal("inconsistent export succeeded")
				}
				if _, err := os.Stat(dir); !os.IsNotExist(err) {
					t.Fatal("partial export", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "grpc-stubs.json"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.descriptor == nil {
				if strings.TrimSpace(string(data)) != "[]" {
					t.Fatal(string(data))
				}
				return
			}
			if string(data) != stub {
				t.Fatal(string(data))
			}
			services, err := parseServices(append([]string{"many"}, args...), io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			schema, err := loadGRPCSchema(services[0].descriptor)
			if err != nil || schema.Methods["/grpc.health.v1.Health/Check"] == nil {
				t.Fatal("cannot load exported descriptor", err)
			}
		})
	}
}
