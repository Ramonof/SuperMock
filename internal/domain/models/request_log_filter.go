package models

type RequestLogFilter struct {
	Method  string
	Path    string
	Status  int
	Matched *bool
}
