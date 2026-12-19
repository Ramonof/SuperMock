package models

type OpenAPIContract struct {
	GenerateDocument  bool
	GenerateStubs     bool
	Revision          int64
	Document          string
	ValidateResponses bool
	Mode              string
}

type OpenAPIProjector func(OpenAPIContract, RestStub) (string, error)

type OpenAPIStubGeneration struct {
	PreviousGroups func(string) (map[string]string, error)
	// Nil settings retain the project's current choices.
	Enabled          *bool
	GenerateDocument *bool
	Build            func() ([]RestStub, error)
}
