package models

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
)

type ChunkedDelay struct {
	NumberOfChunks int `json:"numberOfChunks"`
	TotalDuration  int `json:"totalDuration"`
}

func (d *ChunkedDelay) UnmarshalJSON(data []byte) error {
	type fields ChunkedDelay
	var parsed fields
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parsed); err != nil {
		return err
	}
	value := ChunkedDelay(parsed)
	if err := value.Validate(); err != nil {
		return err
	}
	*d = value
	return nil
}

func (d *ChunkedDelay) Validate() error {
	if d != nil && (d.NumberOfChunks < 1 || d.NumberOfChunks > 10000 || d.TotalDuration < 1 || d.TotalDuration > MaxResponseDelayMS) {
		return errors.New("chunked delay requires 1 to 10000 chunks and a duration of 1 to 60000 ms")
	}
	return nil
}

func (d ChunkedDelay) Value() (driver.Value, error) {
	data, err := json.Marshal(d)
	return string(data), err
}

func (d *ChunkedDelay) Scan(value any) error {
	switch data := value.(type) {
	case []byte:
		return json.Unmarshal(data, d)
	case string:
		return json.Unmarshal([]byte(data), d)
	default:
		return fmt.Errorf("unexpected chunked delay type %T", value)
	}
}
