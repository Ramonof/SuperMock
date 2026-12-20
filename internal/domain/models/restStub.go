package models

import "time"

type RestStub struct {
	MappingTemporary      bool               `json:"-" db:"mapping_temporary"`
	MappingUUID           string             `json:"-" db:"mapping_uuid"`
	OpenAPIGroupKey       *string            `json:"-" db:"openapi_group_key"`
	OpenAPISourceHash     *string            `json:"-" db:"openapi_source_hash"`
	OpenAPISourceKey      *string            `json:"-" db:"openapi_source_key"`
	RateLimitName         *string            `json:"rate_limit_name,omitempty" db:"rate_limit_name"`
	EffectiveRateLimit    string             `json:"-" db:"effective_rate_limit"`
	Fault                 ResponseFault      `json:"fault,omitempty" db:"fault"`
	ChunkedDelay          *ChunkedDelay      `json:"chunked_delay,omitempty" db:"chunked_delay"`
	DelayDistribution     *DelayDistribution `json:"delay_distribution,omitempty" db:"delay_distribution"`
	RequestConditions     *RequestConditions `json:"request_conditions,omitempty" db:"request_conditions"`
	Priority              *int32             `json:"priority,omitempty" db:"priority"`
	ID                    int                `json:"id" db:"id"`
	Name                  string             `json:"name" db:"name"`
	ProjectId             int                `json:"project_id" db:"project_id"`
	CreatedAt             time.Time          `json:"created_at" db:"created_at"`
	Path                  string             `json:"path" db:"path"`
	Method                string             `json:"method" db:"method"`
	Type                  string             `json:"type" db:"type"`
	ResponseBody          string             `json:"response_body" db:"response_body"`
	ResponseStatus        int                `json:"response_status" db:"response_status"`
	ResponseHeaders       string             `json:"response_headers" db:"response_headers"`
	ResponseSequence      string             `json:"response_sequence" db:"response_sequence"`
	QueryParams           string             `json:"query_params" db:"query_params"`
	ResponseDelayMs       int                `json:"response_delay_ms" db:"response_delay_ms"`
	ResponseSequenceIndex int64              `json:"-" db:"response_sequence_index"`
}

type RestRequestLog struct {
	ResponseUUID     string           `json:"response_uuid,omitempty" db:"response_uuid"`
	WebhookMessages  WebhookMessages  `json:"webhook_messages,omitempty" db:"webhook_messages"`
	WebhookTrace     *string          `json:"-" db:"webhook_trace"`
	WebhookEvents    WebhookEvents    `json:"webhook_events,omitempty" db:"webhook_events"`
	GrpcCode         *int             `json:"grpc_code,omitempty" db:"grpc_code"`
	GrpcReason       string           `json:"grpc_reason,omitempty" db:"grpc_reason"`
	GrpcStubID       *int             `json:"grpc_stub_id,omitempty" db:"grpc_stub_id"`
	RequestFields    *JournalFields   `json:"request_fields,omitempty" db:"request_fields"`
	HasRequestFields bool             `json:"has_request_fields,omitempty" db:"has_request_fields"`
	BinaryBody       *[]byte          `json:"request_body_base64,omitempty" db:"binary_body"`
	RequestBody      *string          `json:"request_body,omitempty" db:"request_body"`
	HasRequestBody   bool             `json:"has_request_body,omitempty" db:"has_request_body"`
	GraphQLCapture   *GraphQLCapture  `json:"-" db:"-"`
	Convertible      bool             `json:"can_convert,omitempty" db:"can_convert"`
	ValidationIssues ValidationIssues `json:"validation_issues,omitempty" db:"validation_issues"`
	NearMisses       NearMisses       `json:"near_misses,omitempty" db:"near_misses"`
	ID               int64            `json:"id" db:"id"`
	ProjectID        int              `json:"project_id" db:"project_id"`
	StubID           *int             `json:"stub_id" db:"stub_id"`
	Method           string           `json:"method" db:"method"`
	Path             string           `json:"path" db:"path"`
	Status           int              `json:"status" db:"status"`
	Matched          bool             `json:"matched" db:"matched"`
	CreatedAt        string           `json:"created_at" db:"created_at"`
}
