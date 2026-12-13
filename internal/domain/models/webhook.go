package models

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
