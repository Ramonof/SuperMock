package models

// MockAuth controls calls to a project's HTTP stubs, independently of the
// administrative API. Secret is a verifier and is never part of a response.
type MockAuth struct {
	Kind     string `db:"kind" json:"type"`
	Username string `db:"username" json:"username,omitempty"`
	Secret   string `db:"secret" json:"-"`
}
