package models

type User struct {
	Workspace    string `json:"-" db:"-"`
	ID           int    `json:"id" db:"id"`
	Username     string `json:"user" db:"username"`
	Role         string `json:"role" db:"role"`
	PasswordHash string `json:"-" db:"password_hash"`
}

// UserProfile is returned only by the account API. Membership lists and
// authentication responses must not expose personal contact preferences.
type UserProfile struct {
	User
	EmailAddress        string `json:"emailAddress" db:"email_address"`
	ShareDirectoryEmail bool   `json:"shareDirectoryEmail,omitempty" db:"share_directory_email"`
	MarketingOptIn      bool   `json:"marketingOptIn" db:"marketing_opt_in"`
}
