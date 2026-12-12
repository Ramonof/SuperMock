package grpcschema

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/jhump/protoreflect/desc/protoparse"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

var ErrPackageConflict = errors.New("a descriptor package already has a separately uploaded .proto in this project")

const MaxBytes = 16 << 20

type Schema struct {
	files    *protoregistry.Files
	Methods  map[string]protoreflect.MethodDescriptor
	Types    *dynamicpb.Types
	Packages []string
}

func compile(files *protoregistry.Files) *Schema {
	s := &Schema{files: files, Methods: make(map[string]protoreflect.MethodDescriptor), Types: dynamicpb.NewTypes(files)}
	packages := map[string]bool{}
	files.RangeFiles(func(f protoreflect.FileDescriptor) bool {
		for i := 0; i < f.Services().Len(); i++ {
			svc := f.Services().Get(i)
			for j := 0; j < svc.Methods().Len(); j++ {
				method := svc.Methods().Get(j)
				s.Methods["/"+string(svc.FullName())+"/"+string(method.Name())] = method
				packages[string(f.Package())] = true
			}
		}
		return true
	})
	for p := range packages {
		s.Packages = append(s.Packages, p)
	}
	sort.Strings(s.Packages)
	return s
}

func Parse(data []byte) (*Schema, error) {
	var set descriptorpb.FileDescriptorSet
	if len(data) > MaxBytes || proto.Unmarshal(data, &set) != nil || len(set.File) == 0 {
		return nil, errors.New("expected a protobuf FileDescriptorSet (16 MiB maximum)")
	}
	files, err := protodesc.NewFiles(&set)
	if err != nil {
		return nil, fmt.Errorf("load gRPC descriptor set: %w", err)
	}
	s := compile(files)
	if len(s.Methods) == 0 {
		return nil, errors.New("no RPC methods in descriptor set")
	}
	return s, nil
}

type Reader interface {
	DescriptorForProto(context.Context, int) ([]byte, error)
}

func Load(ctx context.Context, record models.GrpcProto, reader Reader) (*Schema, error) {
	if record.ProtoFile == "" {
		if reader == nil {
			return nil, errors.New("no descriptor reader")
		}
		data, err := reader.DescriptorForProto(ctx, record.Id)
		if err != nil {
			return nil, err
		}
		return Parse(data)
	}
	file, err := ParseSource(record.ProtoFile)
	if err != nil {
		return nil, err
	}
	files := new(protoregistry.Files)
	var register func(protoreflect.FileDescriptor) error
	register = func(file protoreflect.FileDescriptor) error {
		if _, err := files.FindFileByPath(file.Path()); err == nil {
			return nil
		}
		if err := files.RegisterFile(file); err != nil {
			return err
		}
		for i := 0; i < file.Imports().Len(); i++ {
			if err := register(file.Imports().Get(i).FileDescriptor); err != nil {
				return err
			}
		}
		return nil
	}
	if err := register(file); err != nil {
		return nil, err
	}
	return compile(files), nil
}

var ErrInvalidSource = errors.New("invalid protobuf source")

func ParseSource(source string) (protoreflect.FileDescriptor, error) {
	if strings.TrimSpace(source) == "" {
		return nil, fmt.Errorf("%w: file is empty", ErrInvalidSource)
	}
	parser := protoparse.Parser{Accessor: protoparse.FileContentsFromMap(map[string]string{"service.proto": source})}
	files, err := parser.ParseFiles("service.proto")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidSource, err)
	}
	return files[0].UnwrapFile(), nil
}

func (s *Schema) DescriptorSet() ([]byte, error) {
	var set descriptorpb.FileDescriptorSet
	s.files.RangeFiles(func(file protoreflect.FileDescriptor) bool {
		set.File = append(set.File, protodesc.ToFileDescriptorProto(file))
		return true
	})
	sort.Slice(set.File, func(i, j int) bool { return set.File[i].GetName() < set.File[j].GetName() })
	return proto.MarshalOptions{Deterministic: true}.Marshal(&set)
}
