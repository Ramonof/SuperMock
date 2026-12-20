package models

import (
	"regexp"
	"time"
)

// MockAPI keeps the WireMock API's string ID separate from the legacy
// numeric project JSON. Host is derived from the current deployment.
type MockAPI struct {
	Role        string    `json:"role,omitempty"`
	Description string    `json:"description,omitempty"`
	CreatedDate time.Time `json:"createdDate,omitzero"`
	ID          int       `json:"id,string"`
	Name        string    `json:"name"`
	Hostname    string    `json:"hostname,omitempty"`
	Host        string    `json:"host,omitempty"`
}

var mockLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func ValidMockLabel(label string) bool { return mockLabel.MatchString(label) }

// MockAPIUpdate distinguishes an omitted field from an explicit release of the hostname.
type MockAPIUpdate struct {
	Description *string `json:"description,omitempty"`
	Name        *string `json:"name,omitempty"`
	Hostname    *string `json:"hostname,omitempty"`
}
