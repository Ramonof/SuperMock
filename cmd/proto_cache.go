package app

import (
	"fmt"
	"io"
	"strings"
	"sync"

	"SuperStub/internal/domain/models"
	"github.com/jhump/protoreflect/desc"
	"github.com/jhump/protoreflect/desc/protoparse"
)

const maxCachedProtoDescriptors = 256

type protoDescriptorCache struct {
	mu    sync.Mutex
	byID  map[int]*desc.FileDescriptor
	order []int
}

func (cache *protoDescriptorCache) get(record models.GrpcProto) (*desc.FileDescriptor, error) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.byID == nil {
		cache.byID = make(map[int]*desc.FileDescriptor)
	}
	if descriptor := cache.byID[record.Id]; descriptor != nil {
		return descriptor, nil
	}
	parser := protoparse.Parser{
		Accessor: func(filename string) (io.ReadCloser, error) {
			if filename != "service.proto" {
				return nil, fmt.Errorf("proto import %q is unavailable", filename)
			}
			return io.NopCloser(strings.NewReader(record.ProtoFile)), nil
		},
	}
	files, err := parser.ParseFiles("service.proto")
	if err != nil {
		return nil, err
	}
	if len(files) != 1 {
		return nil, fmt.Errorf("proto returned %d file descriptors", len(files))
	}
	if len(cache.order) >= maxCachedProtoDescriptors {
		delete(cache.byID, cache.order[0])
		cache.order = cache.order[1:]
	}
	cache.byID[record.Id] = files[0]
	cache.order = append(cache.order, record.Id)
	return files[0], nil
}
