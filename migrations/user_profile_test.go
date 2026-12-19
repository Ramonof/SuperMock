package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 84_user_profile.up.sql
var profileUp string

//go:embed 84_user_profile.down.sql
var profileDown string

func TestUserContactPreferencesMigration(t *testing.T) {
	tx := migrationTx(t, "supermock_user_profile")
	execSQL(t, tx, "CREATE TABLE users(id int PRIMARY KEY, username text); INSERT INTO users VALUES (1, 'reader')")
	execSQL(t, tx, profileUp)
	var unchanged bool
	if err := tx.QueryRow("SELECT email_address='' AND NOT marketing_opt_in FROM users WHERE id=1").Scan(&unchanged); err != nil || !unchanged {
		t.Fatal("existing user must start opted out", err)
	}
	execSQL(t, tx, "UPDATE users SET email_address='reader@example.org', marketing_opt_in=true")
	execSQL(t, tx, profileDown)
	var username string
	if err := tx.QueryRow("SELECT username FROM users WHERE id=1").Scan(&username); err != nil || username != "reader" {
		t.Fatal(username, err)
	}
	execSQL(t, tx, profileUp)
}
