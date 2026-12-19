package audit

import (
	"context"
	"log/slog"
)

type loginRecorder interface {
	RecordLogin(context.Context, int, string) error
}

// Only the verified local account is recorded. The authentication provider
// never receives the submitted credentials a second time.
func Login(ctx context.Context, provider any, id int, username string) {
	if recorder, ok := provider.(loginRecorder); ok {
		if err := recorder.RecordLogin(ctx, id, username); err != nil {
			// Audit storage failure must not prevent recovery through the admin account.
			slog.WarnContext(ctx, "could not record successful login", "user_id", id)
		}
	}
}
