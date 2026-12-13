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

type WebhookMessage struct {
	URL            string              `json:"url,omitempty"`
	Headers        map[string][]string `json:"headers,omitempty"`
	HeadersOmitted bool                `json:"headersOmitted,omitempty"`
	Body           *string             `json:"body,omitempty"`
	BodyEncoding   string              `json:"bodyEncoding,omitempty"`
	BodyOmitted    string              `json:"bodyOmitted,omitempty"`
}
type WebhookExchange struct {
	Request  WebhookMessage  `json:"request"`
	Response *WebhookMessage `json:"response,omitempty"`
}
type WebhookEvent struct {
	HasMessages bool             `json:"hasMessages,omitempty"`
	Messages    *WebhookExchange `json:"-"`
	Result      string           `json:"result"`
	Method      string           `json:"method,omitempty"`
	Origin      string           `json:"origin,omitempty"`
	Status      int              `json:"status,omitempty"`
	Started     *time.Time       `json:"started,omitempty"`
	Finished    *time.Time       `json:"finished,omitempty"`
}

type WebhookMessages map[string]WebhookExchange

func (m *WebhookMessages) Scan(value any) error {
	if value == nil {
		*m = nil
		return nil
	}
	if raw, ok := value.([]byte); ok {
		return json.Unmarshal(raw, m)
	}
	return fmt.Errorf("unexpected webhook messages type %T", value)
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
