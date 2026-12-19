package postgresql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"testing"

	"SuperStub/internal/mocksign"
)

func TestTemplateSigningSettings(t *testing.T) {
	ctx := context.Background()
	s := auditTestStorage(t, 78)
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{6}, 32)))
	input := mocksign.Input{HMAC: "mock-project-secret"}
	if err := s.SaveTemplateSigner(ctx, 1, input); err != nil {
		t.Fatal(err)
	}
	var envelope []byte
	if err := s.db.Get(&envelope, "SELECT envelope FROM project_template_signing WHERE project_id=1"); err != nil || bytes.Contains(envelope, []byte(input.HMAC)) {
		t.Fatal("expected encrypted signing settings", err)
	}
	if _, err := mocksign.Open(2, envelope); err == nil {
		t.Fatal("cross-project key reuse")
	}
	if err := s.SaveTemplateSigner(ctx, 1, mocksign.Input{}); !errors.Is(err, mocksign.ErrSettings) {
		t.Fatal(err)
	}
	signer, err := s.TemplateSigner(ctx, 1)
	if err != nil || !signer.Public().HasHMAC {
		t.Fatal(err)
	}
	if _, err = signer.Certificate("pem"); !errors.Is(err, mocksign.ErrMissing) {
		t.Fatal(err)
	}
	if _, err = signer.Sign("rsa-sha256", nil); !errors.Is(err, mocksign.ErrMissing) {
		t.Fatal(err)
	}
	if err = s.DeleteTemplateSigner(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = s.TemplateSigner(ctx, 1); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}
