package models

type ProxyRecording struct {
	WireOptions         string `db:"wire_options" json:"-"`
	TransformationRules string `db:"transformation_rules" json:"-"`
	DuplicatePolicy     string `db:"duplicate_policy" json:"duplicatePolicy,omitempty"`
	ID                  int64  `db:"session_id" json:"id,string,omitempty"`
	Target              string `db:"target" json:"target,omitempty"`
}
