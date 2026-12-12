package rest

import "SuperStub/internal/domain/models"

// OpenAPI has one operation per path and method. This extension preserves
// its individual mock responses without exporting database identifiers.
type openAPIVariant struct {
	RateLimitName *string                   `json:"rate_limit_name,omitempty"`
	Fault         models.ResponseFault      `json:"fault,omitempty"`
	ChunkedDelay  *models.ChunkedDelay      `json:"chunked_delay,omitempty"`
	Distribution  *models.DelayDistribution `json:"delay_distribution,omitempty"`
	Conditions    *models.RequestConditions `json:"request_conditions,omitempty"`
	Priority      *int32                    `json:"priority,omitempty"`
	Name          string                    `json:"name"`
	Query         string                    `json:"query_params"`
	Type          string                    `json:"type"`
	Body          string                    `json:"response_body"`
	Headers       string                    `json:"response_headers"`
	Status        int                       `json:"response_status"`
	Delay         int                       `json:"response_delay_ms"`
	Sequence      string                    `json:"response_sequence"`
}

func variantFromStub(s models.RestStub) openAPIVariant {
	return openAPIVariant{RateLimitName: s.RateLimitName, Fault: s.Fault, ChunkedDelay: s.ChunkedDelay, Conditions: s.RequestConditions, Priority: s.Priority, Name: s.Name, Query: s.QueryParams, Type: s.Type, Body: s.ResponseBody, Headers: s.ResponseHeaders, Status: s.ResponseStatus, Delay: s.ResponseDelayMs, Distribution: s.DelayDistribution, Sequence: s.ResponseSequence}
}

func (v openAPIVariant) stub(project int, path, method string) models.RestStub {
	return models.RestStub{RateLimitName: v.RateLimitName, Fault: v.Fault, ChunkedDelay: v.ChunkedDelay, RequestConditions: v.Conditions, Priority: v.Priority, ProjectId: project, Path: path, Method: method, Name: v.Name, QueryParams: v.Query, Type: v.Type, ResponseBody: v.Body, ResponseHeaders: v.Headers, ResponseStatus: v.Status, ResponseDelayMs: v.Delay, DelayDistribution: v.Distribution, ResponseSequence: v.Sequence}
}
