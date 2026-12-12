package models

import "fmt"

type ResponseFault string

const (
	EmptyResponse       ResponseFault = "EMPTY_RESPONSE"
	RandomDataThenClose ResponseFault = "RANDOM_DATA_THEN_CLOSE"
	MalformedChunk      ResponseFault = "MALFORMED_RESPONSE_CHUNK"
	ConnectionReset     ResponseFault = "CONNECTION_RESET_BY_PEER"
)

func (f ResponseFault) Validate() error {
	switch f {
	case "", EmptyResponse, RandomDataThenClose, MalformedChunk, ConnectionReset:
		return nil
	default:
		return fmt.Errorf("unknown response fault %q", f)
	}
}
