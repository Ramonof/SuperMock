package models

type OpenAPIContract struct {
	GenerateStubs     bool
	Revision          int64
	Document          string
	ValidateResponses bool
	Mode              string
}

type OpenAPIStubGeneration struct {
	// A nil setting retains the project's current choice.
	Enabled *bool
	Build   func() ([]RestStub, error)
}
