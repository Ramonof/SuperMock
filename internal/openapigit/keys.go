package openapigit

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// SSHKey is the public directory entry. The sealed private key stays in storage.
type SSHKey struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Repository string `json:"repository"`
	PublicKey  string `json:"publicKey" db:"public_key"`
}

var ErrKeyName = errors.New("expected a key name of 1 to 100 characters without control characters")

func ValidKeyName(name string) bool {
	return name != "" && strings.TrimSpace(name) == name && utf8.ValidString(name) && utf8.RuneCountInString(name) <= 100 && strings.IndexFunc(name, unicode.IsControl) < 0
}

func sharedScope(id, repository string) string {
	return "openapi-git-shared:" + id + ":" + repository
}

func NewSSHKey(name, repository string) (SSHKey, []byte, error) {
	if !ValidKeyName(name) {
		return SSHKey{}, nil, ErrKeyName
	}
	if _, err := (Config{Repository: repository}).Remote(); err != nil {
		return SSHKey{}, nil, err
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return SSHKey{}, nil, err
	}
	key := SSHKey{ID: id.String(), Name: name, Repository: repository}
	public, envelope, err := generateDeployKey(sharedScope(key.ID, repository))
	if err != nil {
		return SSHKey{}, nil, err
	}
	key.PublicKey = public
	return key, envelope, nil
}
