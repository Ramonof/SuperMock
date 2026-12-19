package models

import "time"

type Invitation struct {
	ID        string    `db:"id" json:"id"`
	SenderID  int       `db:"sender_id" json:"senderId,string"`
	Recipient string    `db:"recipient" json:"recipientEmailAddress"`
	Role      string    `db:"role" json:"role"`
	Created   time.Time `db:"created" json:"created"`
	ExpiresAt time.Time `db:"expires_at" json:"expiresAt"`
	NewUser   bool      `db:"new_user" json:"newUser"`
}
