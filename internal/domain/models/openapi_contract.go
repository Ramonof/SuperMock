package models

type OpenAPIContract struct {
	PublicDocumentation bool
	PortalOIDC          bool
	GenerateDefaults    bool
	GenerateDocument    bool
	GenerateStubs       bool
	Revision            int64
	Document            string
	ValidateResponses   bool
	Mode                string
}

type OpenAPIProjector func(OpenAPIContract, RestStub) (string, error)

type OpenAPIStubGeneration struct {
	PreviousGroups func(string) (map[string]string, error)
	// Nil settings retain the project's current choices.
	Enabled             *bool
	PublicDocumentation *bool
	PortalOIDC          *bool
	GenerateDefaults    *bool
	GenerateDocument    *bool
	Build               func(defaults bool) ([]RestStub, error)
}
