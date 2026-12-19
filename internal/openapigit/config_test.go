package openapigit

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestConfigAndKeyIsolation(t *testing.T) {
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	c := Config{Repository: "git@example.org:team/api.git", Branch: "feature/reference", File: "specs/api.yaml"}
	s, err := NewSettings(7, c)
	if err != nil {
		t.Fatal(err)
	}
	key, err := s.privateKey(7)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey([]byte(key))
	if err != nil || strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) != s.PublicKey {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(s)
	if bytes.Contains(encoded, []byte("PRIVATE")) || bytes.Contains(encoded, []byte(base64.StdEncoding.EncodeToString(s.Envelope))) {
		t.Fatal("key envelope exposed")
	}
	if _, err := s.privateKey(8); err == nil {
		t.Fatal("wrong project")
	}
	s.Repository = "git@example.org:other.git"
	if _, err := s.privateKey(7); err == nil {
		t.Fatal("wrong repository")
	}
	for _, bad := range []string{"file:///tmp/repo", "https://example.org/repo", "ssh://u:pw@git.example/repo", "-x@host:path", "git@host:../repo", "git@host:a b", "git@host:r?foo", "ssh://git@host:0/repo", "ssh://git@host/a%20b"} {
		input := c
		input.Repository = bad
		if input.Validate() == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, bad := range []string{"../spec", "/root", "-f", "a//b", ".git/config", "one\\two", "x:target", "name\nfile"} {
		input := c
		input.File = bad
		if input.Validate() == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	t.Setenv("SUPERMOCK_GIT_KNOWN_HOSTS", "* "+s.PublicKey)
	if !errors.Is(TestConnection(context.Background(), 7, s), ErrHost) {
		t.Fatal("wildcard destination")
	}
}

// Exercise the real Git and OpenSSH clients against a disposable loopback
// server. Only the two Git service names can run, always in this test's repo.
func testRepository(t *testing.T) (Settings, string) {
	return testRepositoryWithKey(t, false)
}

func testRepositoryWithKey(t *testing.T, shared bool) (Settings, string) {
	t.Helper()
	for _, tool := range []string{"git", "ssh"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
	}
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	dir := t.TempDir()
	gitTest(t, dir, "init", "--quiet", "--initial-branch=main")
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@localhost", "commit", "--allow-empty", "-m", "initial")
	gitTest(t, dir, "config", "receive.denyCurrentBranch", "updateInstead")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	config := Config{Repository: "ssh://git@" + listener.Addr().String() + "/api.git", Branch: "main", File: "specs/api.yaml"}
	var s Settings
	if shared {
		key, sealed, e := NewSSHKey("test", config.Repository)
		if e != nil {
			t.Fatal(e)
		}
		config.KeyID = key.ID
		s = Settings{Config: config, PublicKey: key.PublicKey, Envelope: sealed}
	} else {
		s, err = NewSettings(7, config)
	}
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if meta.User() == "git" && strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) == s.PublicKey {
			return nil, nil
		}
		return nil, errors.New("wrong key")
	}}
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	host, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AddHostKey(host)
	t.Setenv("SUPERMOCK_GIT_KNOWN_HOSTS", "[127.0.0.1]:"+strings.Split(listener.Addr().String(), ":")[1]+" "+string(ssh.MarshalAuthorizedKey(host.PublicKey())))
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveTestGit(conn, cfg, dir)
		}
	}()
	return s, dir
}

func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func serveTestGit(conn net.Conn, cfg *ssh.ServerConfig, dir string) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	server, channels, requests, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer server.Close()
	go ssh.DiscardRequests(requests)
	for channel := range channels {
		stream, reqs, err := channel.Accept()
		if err != nil {
			return
		}
		defer stream.Close()
		for req := range reqs {
			var msg struct{ Command string }
			if req.Type != "exec" || ssh.Unmarshal(req.Payload, &msg) != nil {
				req.Reply(false, nil)
				continue
			}
			var service string
			switch msg.Command {
			case "git-upload-pack '/api.git'":
				service = "upload-pack"
			case "git-receive-pack '/api.git'":
				service = "receive-pack"
			default:
				req.Reply(false, nil)
				return
			}
			req.Reply(true, nil)
			cmd := exec.Command("git", service, ".")
			cmd.Dir = dir
			cmd.Stdout, cmd.Stderr = stream, stream.Stderr()
			stdin, _ := cmd.StdinPipe()
			go func() { io.Copy(stdin, stream); stdin.Close() }()
			var status uint32
			if err := cmd.Run(); err != nil {
				status = 1
			}
			stream.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
			stream.Close()
			break
		}
	}
}

func TestSharedKeySSHRepository(t *testing.T) {
	s, _ := testRepositoryWithKey(t, true)
	if _, err := NewSettings(7, s.Config); err == nil {
		t.Fatal("minted key for shared ID")
	}
	for _, project := range []int{7, 12} {
		if err := TestConnection(context.Background(), project, s); err != nil {
			t.Fatal(err)
		}
	}
	s.KeyID = "broken"
	if s.Validate() == nil {
		t.Fatal("invalid key ID")
	}
}

func TestProbeSSHRepository(t *testing.T) {
	s, _ := testRepository(t)
	if err := TestConnection(context.Background(), 7, s); err != nil {
		t.Fatal(err)
	}
	s.Branch = "absent"
	if err := TestConnection(context.Background(), 7, s); !errors.Is(err, ErrConnection) {
		t.Fatal(err)
	}
}
