package models

import "time"

type ProjectAuditEvent struct {
	ID            int64     `json:"id,string"`
	OccurredAt    time.Time `json:"occurred_at"`
	ResourceType  string    `json:"resource_type"`
	ResourceName  string    `json:"resource_name"`
	Protocol      string    `json:"protocol,omitempty"`
	StubID        int       `json:"stub_id,omitempty"`
	StubName      string    `json:"stub_name,omitempty"`
	Action        string    `json:"action"`
	ChangedFields []string  `json:"changed_fields"`
	Actor         *string   `json:"actor,omitempty"`
}
