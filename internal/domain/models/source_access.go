package models

import "context"

type SourceEntry struct {
	ID        int    `json:"id"`
	ProjectID int    `json:"projectId"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Role      string `json:"role"`
}

type SourceSubject struct {
	Kind string `json:"kind"`
	ID   int    `json:"id"`
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
}

// Bind delegated operations to the exact directory entry that was authorized.
// Project routes have their own membership checks and do not carry this scope.
type sourceScopeKey struct{}

func WithSourceScope(ctx context.Context, id int) context.Context {
	return context.WithValue(ctx, sourceScopeKey{}, id)
}
func SourceScope(ctx context.Context) (int, bool) {
	id, ok := ctx.Value(sourceScopeKey{}).(int)
	return id, ok
}
