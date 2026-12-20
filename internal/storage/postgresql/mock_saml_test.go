package postgresql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"testing"

	"SuperStub/internal/mockidp"
)

func TestMockSAMLProjectPersistence(t *testing.T) {
	s := auditTestStorage(t, 117)
	ctx := context.Background()
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{52}, 32)))
	if _, err := s.MockSAMLKeys(ctx, 9999000); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	a, err := s.MockSAMLKeys(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.MockSAMLKeys(ctx, 1)
	if err != nil || !bytes.Equal(a.PEM(), b.PEM()) {
		t.Fatal("unstable certificate", err)
	}
	var envelope []byte
	if err = s.db.Get(&envelope, "SELECT envelope FROM project_mock_saml WHERE project_id=1"); err != nil {
		t.Fatal(err)
	}
	if _, err = mockidp.OpenSAMLKeys(2, envelope); err == nil {
		t.Fatal("wrong project opened key")
	}
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", "")
	if _, err = s.MockSAMLKeys(ctx, 1); err == nil {
		t.Fatal("expected key error, not a replacement")
	}
	if _, err = s.db.Exec("DELETE FROM projects WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = s.db.Get(&count, "SELECT COUNT(*) FROM project_mock_saml"); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}
