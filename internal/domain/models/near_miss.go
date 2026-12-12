package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

type NearMiss struct {
	StubID      int      `json:"stub_id"`
	Name        string   `json:"name"`
	Method      string   `json:"method"`
	Path        string   `json:"path"`
	Differences []string `json:"differences"`
}

type NearMisses []NearMiss

func (m NearMisses) Value() (driver.Value, error) {
	if len(m) == 0 {
		return nil, nil
	}
	data, err := json.Marshal(m)
	return string(data), err
}

func (m *NearMisses) Scan(value any) error {
	switch v := value.(type) {
	case nil:
		*m = nil
		return nil
	case []byte:
		return json.Unmarshal(v, m)
	case string:
		return json.Unmarshal([]byte(v), m)
	default:
		return fmt.Errorf("unexpected near misses type %T", value)
	}
}
