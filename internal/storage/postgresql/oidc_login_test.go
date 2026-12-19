package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestOIDCLoginConsumesMatchingAttemptExactlyOnce(t *testing.T) {
	s := auditTestStorage(t, 87)
	ctx := context.Background()
	login := models.OIDCLogin{State: "state", Nonce: "nonce", Issuer: "https://provider", ClientID: "app", RedirectURI: "https://ui/login", Challenge: "browser"}
	if err := s.StartOIDCLogin(ctx, login); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*models.OIDCLogin){
		func(v *models.OIDCLogin) { v.State += "x" }, func(v *models.OIDCLogin) { v.Challenge += "x" },
		func(v *models.OIDCLogin) { v.Issuer += "x" }, func(v *models.OIDCLogin) { v.ClientID += "x" },
		func(v *models.OIDCLogin) { v.RedirectURI += "x" },
	} {
		other := login
		mutate(&other)
		if _, err := s.ConsumeOIDCLogin(ctx, other); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(other, err)
		}
	}
	nonce, err := s.ConsumeOIDCLogin(ctx, login)
	if err != nil || nonce != "nonce" {
		t.Fatal(nonce, err)
	}
	if _, err := s.ConsumeOIDCLogin(ctx, login); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err := s.StartOIDCLogin(ctx, login); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE oidc_logins SET expires_at=now()-interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConsumeOIDCLogin(ctx, login); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err := s.StartOIDCLogin(ctx, login); err != nil {
		t.Fatal("expired login not collected", err)
	}
	if _, err := s.db.Exec(`INSERT INTO oidc_logins (state,nonce,challenge,issuer,client_id,redirect_uri)
		SELECT i::text,'n','c','i','id','url' FROM generate_series(1,9999) i`); err != nil {
		t.Fatal(err)
	}
	login.State = "excess"
	if err := s.StartOIDCLogin(ctx, login); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
}
