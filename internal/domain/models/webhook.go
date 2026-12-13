package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

type Webhook struct {
	Method  string             `json:"method"`
	URL     string             `json:"url"`
	Headers map[string]string  `json:"headers,omitempty"`
	Body    string             `json:"body,omitempty"`
	Delay   *DelayDistribution `json:"delay,omitempty"`
}

func (s RestStub) Webhooks() []Webhook {
	if s.RequestConditions == nil {
		return nil
	}
	return s.RequestConditions.Webhooks
}

type WebhookEvent struct {
	Result   string     `json:"result"`
	Method   string     `json:"method,omitempty"`
	Origin   string     `json:"origin,omitempty"`
	Status   int        `json:"status,omitempty"`
	Started  *time.Time `json:"started,omitempty"`
	Finished *time.Time `json:"finished,omitempty"`
}

type WebhookEvents []WebhookEvent

func (e WebhookEvents) Value() (driver.Value, error) {
	if len(e) == 0 {
		return nil, nil
	}
	return json.Marshal(e)
}

func (e *WebhookEvents) Scan(value any) error {
	if value == nil {
		*e = nil
		return nil
	}
	if raw, ok := value.([]byte); ok {
		return json.Unmarshal(raw, e)
	}
	return fmt.Errorf("unexpected webhook events type %T", value)
}
