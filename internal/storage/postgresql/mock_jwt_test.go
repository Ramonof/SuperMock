package postgresql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/mockjwt"
)

func TestMockJWTProjectPersistence(t *testing.T) {
	s := auditTestStorage(t, 77)
	ctx := context.Background()
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", "")
	if _, err := s.MockJWTKeys(ctx, 1); !errors.Is(err, dbsource.ErrKey) {
		t.Fatal(err)
	}
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{18}, 32)))
	if _, err := s.MockJWTKeys(ctx, 90000); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	keys, err := s.MockJWTKeys(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	settings := keys.Settings(true)
	var envelope []byte
	if err = s.db.Get(&envelope, "SELECT key_envelope FROM project_mock_jwt WHERE project_id=1"); err != nil || bytes.Contains(envelope, []byte(settings["hs256Secret"])) {
		t.Fatal("invalid key storage", err)
	}
	if _, err = mockjwt.Open(2, envelope); err == nil {
		t.Fatal("credential opened in wrong project")
	}
	again, err := s.MockJWTKeys(ctx, 1)
	if err != nil || again.Settings(true)["hs256Secret"] != settings["hs256Secret"] {
		t.Fatal("key changed", err)
	}
	err = s.WithDynamicState(ctx, 1, func(tx models.DynamicState) error {
		k, err := tx.(projectStateTx).MockJWTKeys(ctx, 1)
		if err != nil {
			return err
		}
		if k.Settings(false)["rs256PublicKeyId"] != settings["rs256PublicKeyId"] {
			return errors.New("inconsistent JWKS")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{19}, 32)))
	if _, err = s.MockJWTKeys(ctx, 1); err == nil {
		t.Fatal("unexpected key replacement")
	}
}
