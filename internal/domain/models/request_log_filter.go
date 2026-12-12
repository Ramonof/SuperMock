package models

type RequestLogFilter struct {
	Search       string
	BodyContains string
	BodyRules    *RequestConditions
	Method       string
	Path         string
	Status       int
	Matched      *bool
}
