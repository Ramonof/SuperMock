package models

import "time"

// WireJournalEntry keeps the Cloud identifier and typed timestamp outside
// the native journal's numeric ID and timestamp formatting.
type WireJournalEntry struct {
	RestRequestLog
	UUID     string    `db:"request_uuid"`
	LoggedAt time.Time `db:"logged_at"`
}
