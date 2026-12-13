package storage

import "errors"

var (
	ErrUserExists          = errors.New("stub already exists")
	ErrUserNotFound        = errors.New("stub not found")
	ErrAppNotFound         = errors.New("project not found")
	ErrOpenAPIStubConflict = errors.New("a generated OpenAPI stub conflicts with an existing name or route")
	ErrConflict            = errors.New("resource conflicts with an existing stub")
)
