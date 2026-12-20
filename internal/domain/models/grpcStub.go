package models

import "time"

type GrpcStub struct {
	ResponseTemplate bool                `json:"response_template,omitempty" db:"response_template"`
	RequestMatcher   *GrpcRequestMatcher `json:"request_matcher,omitempty" db:"request_matcher"`
	StatusCode       int                 `json:"status_code,omitempty" db:"status_code"`
	StatusReason     string              `json:"status_reason,omitempty" db:"status_reason"`
	ID               int                 `json:"id" db:"id"`
	Name             string              `json:"name" db:"name"`
	ProjectId        int                 `json:"project_id" db:"project_id"`
	CreatedAt        time.Time           `json:"created_at" db:"created_at"`
	Path             string              `json:"path" db:"path"`
	ResponseBody     string              `json:"response_body" db:"response_body"`
}
