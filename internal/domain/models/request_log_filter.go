package models

type RequestLogFilter struct {
	Search       string
	BodyContains string
	Method       string
	Path         string
	Status       int
	Matched      *bool
}
