package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// WireJournalEntry keeps the Cloud identifier and typed timestamp outside
// the native journal's numeric ID and timestamp formatting.
type WireJournalEntry struct {
	RestRequestLog
	Response *JournalResponse `db:"recorded_response"`
	UUID     string           `db:"request_uuid"`
	LoggedAt time.Time        `db:"logged_at"`
}

// JournalResponse belongs to a single journal row, including its retention policy.
type JournalResponse struct {
	Body    []byte      `json:"body"`
	Headers http.Header `json:"headers,omitempty"`
	Proxied bool        `json:"proxied,omitempty"`
}

func (v *JournalResponse) Value() (driver.Value, error) {
	if v == nil {
		return nil, nil
	}
	return json.Marshal(v)
}
func (v *JournalResponse) Scan(src any) error {
	raw, ok := src.([]byte)
	if !ok {
		return fmt.Errorf("invalid journal response type %T", src)
	}
	return json.Unmarshal(raw, v)
}
