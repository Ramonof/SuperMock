package app

import (
	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"context"
	"sync"
)

const maxCachedProtoDescriptors = 256

type protoDescriptorCache struct {
	mu    sync.Mutex
	byID  map[int]*grpcschema.Schema
	order []int
}

func (cache *protoDescriptorCache) get(ctx context.Context, record models.GrpcProto, reader grpcschema.Reader) (*grpcschema.Schema, error) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.byID == nil {
		cache.byID = make(map[int]*grpcschema.Schema)
	}
	if descriptor := cache.byID[record.Id]; descriptor != nil {
		return descriptor, nil
	}
	schema, err := grpcschema.Load(ctx, record, reader)
	if err != nil {
		return nil, err
	}
	if len(cache.order) >= maxCachedProtoDescriptors {
		delete(cache.byID, cache.order[0])
		cache.order = cache.order[1:]
	}
	cache.byID[record.Id] = schema
	cache.order = append(cache.order, record.Id)
	return schema, nil
}
