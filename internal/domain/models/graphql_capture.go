package models

import (
	"database/sql/driver"
	"encoding/json"
)

// GraphQLCapture contains only the fields needed to replay a recorded response.
type GraphQLCapture struct {
	Query       string
	EscapedPath string
	Body        []byte
	ContentType string
}

func (c GraphQLCapture) Value() (driver.Value, error) { return json.Marshal(c) }
