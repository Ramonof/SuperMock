package models

type ProxyRecording struct {
	DuplicatePolicy string `db:"duplicate_policy" json:"duplicatePolicy,omitempty"`
	ID              int64  `db:"session_id" json:"id,string,omitempty"`
	Target          string `db:"target" json:"target,omitempty"`
}
