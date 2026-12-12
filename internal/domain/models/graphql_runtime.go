package models

// GraphQLRuntime is the project schema and settings at a single revision.
type GraphQLRuntime struct {
	Revision   int64
	Document   string
	Generation string
	Validation string
	Recording  bool
	Federated  bool
}
