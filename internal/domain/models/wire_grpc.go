package models

import "encoding/json"

// The optional HTTP part is a complete WireMock project bundle. Omitting it
// leaves HTTP mappings, scenarios and contract generation settings untouched.
const WireProjectMediaType = "application/vnd.supermock.project+json"

type WireProjectUpload struct {
	HTTP json.RawMessage `json:"http,omitempty"`
	GRPC *WireGRPC       `json:"grpc"`
}

type WireGRPC struct {
	Descriptor []byte     `json:"descriptor"`
	Stubs      []GrpcStub `json:"stubs"`
	IfMatch    string     `json:"ifMatch"`
	SavedTag   string     `json:"-"`
}
