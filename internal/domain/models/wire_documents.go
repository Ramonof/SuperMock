package models

import (
	"crypto/sha256"
	"fmt"
)

// An absent document leaves the destination untouched. An empty IfMatch
// requires that no document exists. Only the server sets Revision after
// compiling against the current validation and federation settings.
type WireDocument struct {
	Data     []byte `json:"data"`
	IfMatch  string `json:"ifMatch"`
	Revision int64  `json:"-"`
}

type WireDocuments struct {
	GRPC     *WireGRPC     `json:"-"`
	GRPCOnly bool          `json:"-"`
	OpenAPI  *WireDocument `json:"openapi,omitempty"`
	GraphQL  *WireDocument `json:"graphql,omitempty"`
}

func WireDocumentTag(data []byte) string {
	if data == nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
