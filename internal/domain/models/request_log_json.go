package models

import "encoding/json"

// Keep the numeric id for existing clients and provide its exact decimal
// representation to JavaScript callers performing per-entry operations.
func (entry RestRequestLog) MarshalJSON() ([]byte, error) {
	type fields RestRequestLog
	return json.Marshal(struct {
		fields
		RequestID int64 `json:"request_id,string"`
	}{fields(entry), entry.ID})
}
