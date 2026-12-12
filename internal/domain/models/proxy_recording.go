package models

type ProxyRecording struct {
	ID     int64  `db:"session_id" json:"id,string,omitempty"`
	Target string `db:"target" json:"target,omitempty"`
}
