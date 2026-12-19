// Package openapigit synchronizes one OpenAPI file with an SSH repository.
package openapigit

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"SuperStub/internal/dbsource"
	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"
)

type Config struct {
	KeyID      string `json:"keyId,omitempty"`
	Repository string `json:"repository"`
	Branch     string `json:"branch"`
	File       string `json:"file"`
}

type Settings struct {
	Config
	Revision     string `json:"revision"`
	PublicKey    string `json:"publicKey"`
	Envelope     []byte `json:"-"`
	SyncedDigest string `json:"-"`
}

var (
	username  = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._-]{0,63}$`)
	hostLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	component = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)
)

func safePath(s string) bool {
	if s == "" || len(s) > 512 || strings.HasPrefix(s, "-") || path.Clean(s) != s {
		return false
	}
	for _, part := range strings.Split(s, "/") {
		if !component.MatchString(part) || part == "." || part == ".." || strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

// Normalizing the two accepted SSH syntaxes also keeps option-like values,
// passwords, local paths and transport helpers out of the Git command line.
func (c Config) Remote() (*url.URL, error) {
	raw := c.Repository
	invalid := errors.New("expected an SSH repository such as git@example.org:team/api.git")
	if len(raw) > 1024 || strings.ContainsAny(raw, "?#%\\ \r\n\t") {
		return nil, invalid
	}
	if !strings.HasPrefix(raw, "ssh://") {
		userHost, p, ok := strings.Cut(raw, ":")
		if !ok || !strings.Contains(userHost, "@") || !safePath(p) {
			return nil, invalid
		}
		raw = "ssh://" + userHost + "/" + p
	}
	u, err := url.Parse(raw)
	if err != nil || u.User == nil || !username.MatchString(u.User.String()) || len(u.Hostname()) > 253 || strings.HasSuffix(u.Host, ":") || !safePath(strings.TrimPrefix(u.Path, "/")) {
		return nil, invalid
	}
	for _, label := range strings.Split(u.Hostname(), ".") {
		if !hostLabel.MatchString(label) {
			return nil, invalid
		}
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != u.Port() {
			return nil, invalid
		}
	}
	return u, nil
}

func (c Config) Validate() error {
	if c.KeyID != "" {
		if id, err := uuid.Parse(c.KeyID); err != nil || id.String() != c.KeyID {
			return errors.New("invalid SSH key ID")
		}
	}
	if _, err := c.Remote(); err != nil {
		return err
	}
	if !safePath(c.Branch) || strings.Contains(c.Branch, "..") || strings.HasSuffix(c.Branch, ".") {
		return errors.New("invalid branch name")
	}
	for _, part := range strings.Split(c.Branch, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return errors.New("invalid branch name")
		}
	}
	if !safePath(c.File) {
		return errors.New("expected a repository-relative OpenAPI file path")
	}
	return nil
}

func (c Config) keyID(project int) string {
	if c.KeyID != "" {
		return sharedScope(c.KeyID, c.Repository)
	}
	return fmt.Sprintf("openapi-git:%d:%s", project, c.Repository)
}

func NewSettings(project int, c Config) (Settings, error) {
	if err := c.Validate(); err != nil {
		return Settings{}, err
	}
	if c.KeyID != "" {
		return Settings{}, errors.New("shared keys must be loaded from the directory")
	}
	public, envelope, err := generateDeployKey(c.keyID(project))
	if err != nil {
		return Settings{}, err
	}
	return Settings{Config: c, PublicKey: public, Envelope: envelope}, nil
}

func generateDeployKey(scope string) (string, []byte, error) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", nil, err
	}
	public, err := ssh.NewPublicKey(private.Public())
	if err != nil {
		return "", nil, err
	}
	block, err := ssh.MarshalPrivateKey(private, "SuperMock OpenAPI")
	if err != nil {
		return "", nil, err
	}
	envelope, err := dbsource.SealPassword(scope, string(pem.EncodeToMemory(block)))
	if err != nil {
		return "", nil, err
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(public))), envelope, nil
}

func (s Settings) privateKey(project int) (string, error) {
	return dbsource.OpenPassword(s.keyID(project), s.Envelope)
}
