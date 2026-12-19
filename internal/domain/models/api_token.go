package models

import "time"

type APITokenStatus struct {
	ID        int64     `db:"id" json:"id,string"`
	CreatedAt time.Time `db:"created_at" json:"createdAt"`
	Linked    bool      `db:"linked" json:"linked"`
}

type APITokenOwner struct {
	User
	TokenID int64 `db:"token_id" json:"-"`
	LinkID  int64 `db:"link_id" json:"-"`
}
