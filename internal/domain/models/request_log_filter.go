package models

type RequestLogFilter struct {
	Search  string
	Method  string
	Path    string
	Status  int
	Matched *bool
}
