package models

import (
	"encoding/json"
	"errors"
)

// A missing field inherits from the base response. Pointers preserve explicit
// empty bodies and zero delays, both of which are meaningful overrides.
type ResponseStep struct {
	Fault        *ResponseFault `json:"fault,omitempty"`
	Chunked      *ChunkedDelay  `json:"chunked_delay,omitempty"`
	chunkedSet   bool
	Distribution *DelayDistribution `json:"delay_distribution,omitempty"`
	Body         *string            `json:"response_body"`
	Delay        *int               `json:"response_delay_ms"`
	Type         string             `json:"type"`
	Headers      string             `json:"response_headers"`
	Status       int                `json:"response_status"`
}

func (s *ResponseStep) UnmarshalJSON(data []byte) error {
	type fields ResponseStep
	var parsed fields
	withChunked := struct {
		*fields
		Chunked json.RawMessage `json:"chunked_delay"`
	}{fields: &parsed}
	if err := json.Unmarshal(data, &withChunked); err != nil {
		return err
	}
	if withChunked.Chunked != nil {
		parsed.chunkedSet = true
		if err := json.Unmarshal(withChunked.Chunked, &parsed.Chunked); err != nil {
			return err
		}
	}
	*s = ResponseStep(parsed)
	return nil
}

func ParseResponseSteps(raw string) ([]*ResponseStep, error) {
	if raw == "" {
		return nil, nil
	}
	var steps []*ResponseStep
	if err := json.Unmarshal([]byte(raw), &steps); err != nil || steps == nil {
		return nil, errors.New("response_sequence must be an array of objects")
	}
	for _, step := range steps {
		if step == nil {
			return nil, errors.New("response_sequence contains a null step")
		}
	}
	return steps, nil
}

func (step ResponseStep) Apply(base RestStub) RestStub {
	base.ResponseSequence = ""
	if step.Fault != nil {
		base.Fault = *step.Fault
	}
	if step.chunkedSet || step.Chunked != nil {
		base.ChunkedDelay = step.Chunked
	}
	if step.Body != nil {
		base.ResponseBody = *step.Body
	} else if (base.Type == "proxy" || base.Type == "mountebank") && step.Type != "" && step.Type != base.Type {
		// A response configuration is never a response payload.
		base.ResponseBody = ""
	}
	if step.Delay != nil {
		base.ResponseDelayMs = *step.Delay
		base.DelayDistribution = nil
	}
	if step.Distribution != nil {
		base.DelayDistribution = step.Distribution
		if step.Delay == nil {
			base.ResponseDelayMs = 0
		}
	}
	if step.Type != "" {
		base.Type = step.Type
	}
	if step.Status != 0 {
		base.ResponseStatus = step.Status
	}
	if step.Headers != "" {
		base.ResponseHeaders = step.Headers
	}
	return base
}
