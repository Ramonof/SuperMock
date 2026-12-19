package models

type User struct {
	ID           int    `json:"id" db:"id"`
	Username     string `json:"user" db:"username"`
	Role         string `json:"role" db:"role"`
	PasswordHash string `json:"-" db:"password_hash"`
}
