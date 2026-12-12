package app

import (
	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"context"
	"crypto/sha256"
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
	source [sha256.Size]byte
}

func (cache *protoDescriptorCache) get(ctx context.Context, record models.GrpcProto, reader grpcschema.Reader) (*grpcschema.Schema, error) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.byID == nil {
		cache.byID = make(map[int]cachedProto)
	}
	hash := sha256.Sum256([]byte(record.ProtoFile))
	entry, exists := cache.byID[record.Id]
	if exists && entry.source == hash {
		return entry.schema, nil
	}
	schema, err := grpcschema.Load(ctx, record, reader)
	if err != nil {
		return nil, err
	}
	if !exists && len(cache.order) >= maxCachedProtoDescriptors {
		delete(cache.byID, cache.order[0])
		cache.order = cache.order[1:]
	}
	cache.byID[record.Id] = cachedProto{schema: schema, source: hash}
	if !exists {
		cache.order = append(cache.order, record.Id)
	}
	return schema, nil
}
