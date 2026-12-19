package storage

import "errors"

var (
	ErrNotProjectAdmin     = errors.New("project administrator required")
	ErrNotTeamAdmin        = errors.New("team administrator required")
	ErrNotWorkspaceAdmin   = errors.New("workspace administrator required")
	ErrLastWorkspaceAdmin  = errors.New("at least one workspace administrator must remain")
	ErrProjectSort         = errors.New("sort by name or createdDate, optionally prefixed with -")
	ErrUserExists          = errors.New("stub already exists")
	ErrUserNotFound        = errors.New("stub not found")
	ErrAppNotFound         = errors.New("project not found")
	ErrOpenAPIStubConflict = errors.New("a generated OpenAPI stub conflicts with an existing name or route")
	ErrConflict            = errors.New("resource conflicts with an existing stub")
)
