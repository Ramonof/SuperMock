package models

import "time"

type AccessibleProject struct {
	ID          int       `json:"id"`
	Name        string    `json:"name"`
	CreatedDate time.Time `json:"createdDate"`
	Role        string    `json:"role"`
	Protocols   []string  `json:"protocols"`
}

type UserProjectFilter struct {
	Name        string
	Protocol    string
	Role        string
	SubjectType string
	SubjectID   int
	Sort        string
	Limit       int
	Offset      int
}
