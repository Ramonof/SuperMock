package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	grpcservice "SuperStub/internal/services/grpc"
	"SuperStub/internal/services/rest"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/dynamicpb"
)

type localGRPC struct{ current atomic.Pointer[grpcSnapshot] }

type grpcSnapshot struct {
	schema            *grpcschema.Schema
	byMethod          map[string][]models.GrpcStub
	descriptor, stubs [sha256.Size]byte
}

// Validate the descriptor and all responses together. An RPC keeps its
// original schema and candidates until the entire call completes.
func (s *localGRPC) reload(dir string) (bool, error) {
	descriptor, err := readExchangeFile(filepath.Join(dir, "grpc.dsc"), grpcschema.MaxBytes)
	if err != nil {
		return false, errors.New("cannot read grpc.dsc")
	}
	data, err := readExchangeFile(filepath.Join(dir, "grpc-stubs.json"), bundleLimit)
	if err != nil {
		return false, errors.New("cannot read grpc-stubs.json")
	}
	snap := &grpcSnapshot{descriptor: sha256.Sum256(descriptor), stubs: sha256.Sum256(data), byMethod: make(map[string][]models.GrpcStub)}
	if old := s.current.Load(); old != nil && old.descriptor == snap.descriptor && old.stubs == snap.stubs {
		return false, nil
	}
	snap.schema, err = grpcschema.Parse(descriptor)
	if err != nil {
		return false, errors.New("invalid grpc.dsc")
	}
	var stubs []models.GrpcStub
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&stubs) != nil || stubs == nil || dec.Decode(new(any)) != io.EOF {
		return false, errors.New("expected an array of gRPC stubs in grpc-stubs.json")
	}
	for i, stub := range stubs {
		if err := snap.schema.ValidateStub(stub); err != nil {
			return false, fmt.Errorf("invalid gRPC stub %d for the current descriptor", i+1)
		}
		if stub.ResponseTemplate && strings.Contains(stub.ResponseBody, "{{") {
			if err := rest.ValidateMessageTemplate(stub.ResponseBody); err != nil {
				return false, fmt.Errorf("invalid gRPC response template in stub %d", i+1)
			}
		}
		snap.byMethod[stub.Path] = append(snap.byMethod[stub.Path], stub)
	}
	// Match the project's SQL ordering: specific matchers before fallback,
	// then increasing ID. Local stubs with equal IDs retain file order.
	for _, group := range snap.byMethod {
		sort.SliceStable(group, func(i, j int) bool {
			if (group[i].RequestMatcher == nil) != (group[j].RequestMatcher == nil) {
				return group[i].RequestMatcher != nil
			}
			return group[i].ID < group[j].ID
		})
	}
	s.current.Store(snap)
	return true, nil
}

func (s *localGRPC) handle(_ any, stream grpc.ServerStream) error {
	snap := s.current.Load()
	path, _ := grpc.MethodFromServerStream(stream)
	method := snap.schema.Methods[path]
	if method == nil || method.IsStreamingServer() || method.IsStreamingClient() {
		return status.Error(codes.Unimplemented, "expected a unary RPC from the configured descriptor")
	}
	req := dynamicpb.NewMessage(method.Input())
	if err := stream.RecvMsg(req); err != nil {
		return err
	}
	stub, err := grpcservice.MatchRequest(snap.byMethod[string(method.FullName())], req, protojson.MarshalOptions{Resolver: snap.schema.Types})
	if err != nil {
		return err
	}
	if stub.StatusCode != 0 {
		return status.Error(codes.Code(stub.StatusCode), stub.StatusReason)
	}
	resp := dynamicpb.NewMessage(method.Output())
	if err := grpcservice.PopulateResponse(stream.Context(), path, stub, req, resp, snap.schema.Types); err != nil {
		return err
	}
	return stream.SendMsg(resp)
}
