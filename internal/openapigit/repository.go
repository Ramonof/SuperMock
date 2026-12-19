package openapigit

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

var (
	ErrHost       = errors.New("configure an exact host key in SUPERMOCK_GIT_KNOWN_HOSTS for this SSH server")
	ErrConnection = errors.New("cannot read the Git branch; check the host key, deploy key, repository and branch")
	ErrGit        = errors.New("Git or OpenSSH is unavailable on this server")
)

// Require explicit known_hosts entries from the operator. Wildcards, hashed
// names and client-provided host keys are not accepted as destinations.
func (c Config) knownHosts() (string, error) {
	u, err := c.Remote()
	if err != nil {
		return "", err
	}
	name := u.Hostname()
	if u.Port() != "" && u.Port() != "22" {
		name = "[" + name + "]:" + u.Port()
	}
	var result strings.Builder
	for _, line := range strings.Split(os.Getenv("SUPERMOCK_GIT_KNOWN_HOSTS"), "\n") {
		marker, names, key, _, _, err := ssh.ParseKnownHosts([]byte(line))
		if err != nil || marker != "" {
			continue
		}
		for _, h := range names {
			if strings.EqualFold(h, name) {
				result.WriteString(name + " " + string(ssh.MarshalAuthorizedKey(key)))
			}
		}
	}
	if result.Len() == 0 {
		return "", ErrHost
	}
	return result.String(), nil
}

type repository struct {
	dir      string
	settings Settings
}

func openRepository(ctx context.Context, project int, s Settings) (*repository, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	hosts, err := s.knownHosts()
	if err != nil {
		return nil, err
	}
	for _, program := range []string{"git", "ssh"} {
		if _, err := exec.LookPath(program); err != nil {
			return nil, ErrGit
		}
	}
	key, err := s.privateKey(project)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "supermock-openapi-git-")
	if err != nil {
		return nil, err
	}
	repo := &repository{dir: dir, settings: s}
	for name, value := range map[string]string{"project-key": key, "known_hosts": hosts} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
			repo.close()
			return nil, err
		}
	}
	if _, err = repo.git(ctx, nil, "init", "--bare", "--quiet", "."); err != nil {
		repo.close()
		return nil, err
	}
	return repo, nil
}
func (r *repository) close() { _ = os.RemoveAll(r.dir) }

type limitedOutput struct{ bytes.Buffer }

func (b *limitedOutput) Write(p []byte) (int, error) {
	if len(p) > (2<<20)-b.Len() {
		return 0, errors.New("Git output too large")
	}
	return b.Buffer.Write(p)
}

func (r *repository) git(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = r.dir
	// Do not inherit a user's credentials, agent, URL rewrites or Git config.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + r.dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=ssh", "GIT_SSH_VARIANT=ssh",
		"GIT_SSH_COMMAND=ssh -F none -i ./project-key -o IdentityAgent=none -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=yes -o GlobalKnownHostsFile=none -o UserKnownHostsFile=./known_hosts -o ConnectTimeout=10",
		"GIT_AUTHOR_NAME=SuperMock", "GIT_AUTHOR_EMAIL=supermock@localhost", "GIT_COMMITTER_NAME=SuperMock", "GIT_COMMITTER_EMAIL=supermock@localhost"}
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdin = bytes.NewReader(input)
	var out limitedOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, ErrConnection
	}
	return out.Bytes(), nil
}

func TestConnection(ctx context.Context, project int, s Settings) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	repo, err := openRepository(ctx, project, s)
	if err != nil {
		return err
	}
	defer repo.close()
	_, err = repo.git(ctx, nil, "ls-remote", "--exit-code", "--heads", "--", s.Repository, "refs/heads/"+s.Branch)
	return err
}
