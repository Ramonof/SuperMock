package models

import "context"

// JournalMatcher runs against the captured input before pagination or deletion.
type JournalMatcher interface {
	MatchRecord(context.Context, RestRequestLog) (bool, error)
}

type RequestLogFilter struct {
	Custom       JournalMatcher
	Protocol     string
	GrpcCode     *int
	Scheme       string
	Host         string
	Port         int
	Search       string
	BodyContains string
	Rules        *RequestConditions
	Method       string
	Path         string
	Status       int
	Matched      *bool
}
