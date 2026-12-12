package models

type OpenAPIContract struct {
	Revision          int64
	Document          string
	ValidateResponses bool
	Mode              string
}
