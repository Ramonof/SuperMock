package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
)

// The gRPC API returns native SuperMock stubs, not WireMock HTTP mappings.
// Check the methods and concrete responses against the downloaded descriptor
// before exposing either file to the recorder.
func (c *adminClient) readGRPCService(ctx context.Context, base, dir string, project int) ([]pullFile, error) {
	files, tag, err := c.downloadGRPC(ctx, base, dir, project)
	if err != nil {
		return nil, err
	}
	return append(files, grpcVersionFile(dir, c.base, project, tag)), nil
}

func (c *adminClient) downloadGRPC(ctx context.Context, base, dir string, project int) ([]pullFile, string, error) {
	data, err := c.download(ctx, base+"/grpc/stub", 20<<20, false)
	if err != nil {
		return nil, "", err
	}
	var stubs []models.GrpcStub
	if err := json.Unmarshal(data, &stubs); err != nil {
		return nil, "", errors.New("invalid gRPC stub list")
	}
	if stubs == nil {
		data = []byte("[]\n")
	}
	descriptor, err := c.download(ctx, base+"/grpc/descriptor-set", grpcschema.MaxBytes, true)
	if err != nil {
		return nil, "", err
	}
	if descriptor == nil && len(stubs) > 0 {
		return nil, "", errors.New("missing descriptor for gRPC stubs")
	}
	if descriptor != nil {
		schema, err := grpcschema.Parse(descriptor)
		if err != nil {
			return nil, "", err
		}
		for i, stub := range stubs {
			if stub.ProjectId != project {
				return nil, "", errors.New("unexpected gRPC stub project")
			}
			if err := schema.ValidateStub(stub); err != nil {
				return nil, "", fmt.Errorf("gRPC stub %d: %w", i+1, err)
			}
		}
	}
	tag, err := grpcschema.ProjectTag(descriptor, stubs)
	if err != nil {
		return nil, "", err
	}
	return []pullFile{{filepath.Join(dir, "grpc-stubs.json"), data}, {filepath.Join(dir, "grpc.dsc"), descriptor}}, tag, nil
}
