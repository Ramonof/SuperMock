package models

import "time"

type StubAuditEvent struct {
	ID            int64     `json:"id,string"`
	OccurredAt    time.Time `json:"occurred_at"`
	Protocol      string    `json:"protocol"`
	StubID        int       `json:"stub_id"`
	StubName      string    `json:"stub_name"`
	Action        string    `json:"action"`
	ChangedFields []string  `json:"changed_fields"`
	Actor         *string   `json:"actor,omitempty"`
}
