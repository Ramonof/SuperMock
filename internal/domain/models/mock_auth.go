package models

// MockAuth controls calls to a project's HTTP stubs, independently of the
// administrative API. Secret stores a verifier or encrypted matcher and is never returned.
type MockAuth struct {
	Kind      string   `db:"kind" json:"type"`
	Username  string   `db:"username" json:"username,omitempty"`
	Header    string   `db:"header_name" json:"header,omitempty"`
	Issuer    string   `json:"issuer,omitempty"`
	Audiences []string `json:"audiences,omitempty"`
	Secret    string   `db:"secret" json:"-"`
}
