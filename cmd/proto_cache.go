package app

import (
	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"context"
	"crypto/sha256"
	"errors"
	"sync"
)

const maxCachedProtoDescriptors = 256

type protoDescriptorCache struct {
	mu    sync.Mutex
	byID  map[int]cachedProto
	order []int
}

type cachedProto struct {
	schema *grpcschema.Schema
	digest [sha256.Size]byte
}

type descriptorCacheReader interface {
	ChangedDescriptor(context.Context, int, []byte) ([]byte, error)
}

func (cache *protoDescriptorCache) get(ctx context.Context, record models.GrpcProto, reader descriptorCacheReader) (*grpcschema.Schema, error) {
	cache.mu.Lock()
	entry, exists := cache.byID[record.Id]
	cache.mu.Unlock()

	var digest [sha256.Size]byte
	var schema *grpcschema.Schema
	var err error
	if record.ProtoFile == "" {
		if reader == nil {
			return nil, errors.New("no descriptor reader")
		}
		var known []byte
		if exists {
			known = entry.digest[:]
		}
		data, err := reader.ChangedDescriptor(ctx, record.Id, known)
		if err != nil {
			return nil, err
		}
		if data == nil && exists {
			return entry.schema, nil
		}
		digest = sha256.Sum256(data)
		compiled, parseErr := grpcschema.Parse(data)
		if parseErr != nil {
			return nil, parseErr
		}
		schema = compiled
	} else {
		digest = sha256.Sum256([]byte(record.ProtoFile))
		if exists && entry.digest == digest {
			return entry.schema, nil
		}
		schema, err = grpcschema.Load(ctx, record, nil)
		if err != nil {
			return nil, err
		}
	}

	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.byID == nil {
		cache.byID = make(map[int]cachedProto)
	}
	if _, ok := cache.byID[record.Id]; !ok {
		if len(cache.order) >= maxCachedProtoDescriptors {
			delete(cache.byID, cache.order[0])
			cache.order = cache.order[1:]
		}
		cache.order = append(cache.order, record.Id)
	}
	cache.byID[record.Id] = cachedProto{schema: schema, digest: digest}
	return schema, nil
}
