package grpcschema

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"SuperStub/internal/domain/models"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

var ErrDescriptorConflict = errors.New("project schemas cannot be combined into one FileDescriptorSet")
var ErrProjectSize = errors.New("project descriptor set exceeds 16 MiB")

// ProjectDescriptorSet combines native .proto sources and uploaded descriptor
// sets. ParseSource gives each native file the same placeholder name, so use
// the source record ID to disambiguate them without renaming their imports.
func ProjectDescriptorSet(ctx context.Context, records []models.GrpcProto, reader Reader) ([]byte, error) {
	files := make(map[string]*descriptorpb.FileDescriptorProto)
	size := 0
	for _, record := range records {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		schema, err := Load(ctx, record, reader)
		if err != nil {
			return nil, err
		}
		schema.files.RangeFiles(func(file protoreflect.FileDescriptor) bool {
			fd := protodesc.ToFileDescriptorProto(file)
			if record.ProtoFile != "" && fd.GetName() == "service.proto" {
				fd.Name = proto.String(fmt.Sprintf("supermock/source-%d.proto", record.Id))
			}
			name := fd.GetName()
			if previous := files[name]; previous != nil {
				if !proto.Equal(previous, fd) {
					err = ErrDescriptorConflict
				}
				return err == nil
			}
			size += proto.Size(fd)
			if size > MaxBytes {
				err = ErrProjectSize
				return false
			}
			files[name] = fd
			return true
		})
		if err != nil {
			return nil, err
		}
	}
	var set descriptorpb.FileDescriptorSet
	for _, name := range slices.Sorted(maps.Keys(files)) {
		set.File = append(set.File, files[name])
	}
	if proto.Size(&set) > MaxBytes {
		return nil, ErrProjectSize
	}
	// Independently valid sources may still declare conflicting symbols.
	if _, err := protodesc.NewFiles(&set); err != nil {
		return nil, ErrDescriptorConflict
	}
	return proto.MarshalOptions{Deterministic: true}.Marshal(&set)
}
