package models

type RequestLogFilter struct {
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
