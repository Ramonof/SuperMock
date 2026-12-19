package openapigit

import (
	"encoding/base64"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"golang.org/x/crypto/ssh"
)

func TestSSHKeyBinding(t *testing.T) {
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	const repo = "git@example.org:team/api.git"
	for _, name := range []string{"", " ", "abc\nxyz", strings.Repeat("ю", 101)} {
		if _, _, err := NewSSHKey(name, repo); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	if _, _, err := NewSSHKey("api", "https://example.org/api"); err == nil {
		t.Fatal("expected SSH enforcement")
	}
	key, sealed, err := NewSSHKey("Общий ключ", repo)
	if err != nil {
		t.Fatal(err)
	}
	private, err := dbsource.OpenPassword(sharedScope(key.ID, repo), sealed)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey([]byte(private))
	if err != nil || strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) != key.PublicKey {
		t.Fatal(err)
	}
	for _, scope := range []string{sharedScope(key.ID, repo+"2"), sharedScope("other", repo), (Config{Repository: repo}).keyID(1)} {
		if _, err := dbsource.OpenPassword(scope, sealed); err == nil {
			t.Error("wrong scope", scope)
		}
	}
}
