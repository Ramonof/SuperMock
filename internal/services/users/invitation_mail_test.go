package users

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
)

func mailTestConfig(addr string) map[string]string {
	return map[string]string{
		"SUPERMOCK_INVITE_SMTP_ADDR":     addr,
		"SUPERMOCK_INVITE_SMTP_FROM":     "supermock@example.org",
		"SUPERMOCK_INVITE_PUBLIC_URL":    "https://app.example.org/",
		"SUPERMOCK_INVITE_SMTP_USERNAME": "local-user",
		"SUPERMOCK_INVITE_SMTP_PASSWORD": "test-secret",
	}
}

func TestInvitationMailConfig(t *testing.T) {
	if m, err := invitationMailConfig(func(string) string { return "" }); err != nil || m != nil {
		t.Fatal("manual mode", err)
	}
	for _, pair := range [][2]string{
		{"PUBLIC_URL", "http://example.org"}, {"PUBLIC_URL", "https://app.example.org/path"},
		{"PUBLIC_URL", "https://evil@example.org"}, {"PUBLIC_URL", "https://example.org?foo"},
		{"SMTP_ADDR", "localhost"}, {"SMTP_ADDR", "localhost:65536"}, {"SMTP_PASSWORD", ""},
		{"SMTP_FROM", "alice@example.org\r\nCc: bob@example.org"},
	} {
		env := mailTestConfig("localhost:587")
		env["SUPERMOCK_INVITE_"+pair[0]] = pair[1]
		if _, err := invitationMailConfig(func(k string) string { return env[k] }); err == nil {
			t.Errorf("accepted bad %s", pair[0])
		}
	}
}

// Only this loopback listener receives the test credentials and token.
func serveInvitationSMTP(l net.Listener, config *tls.Config, advertise bool) (string, error) {
	c, err := l.Accept()
	if err != nil {
		return "", err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	r := textproto.NewReader(bufio.NewReader(c))
	exchange := func(prefix, reply string) error {
		line, err := r.ReadLine()
		if err != nil {
			return err
		}
		if !strings.HasPrefix(line, prefix) {
			return errors.New("expected " + strings.Fields(prefix)[0])
		}
		_, err = fmt.Fprint(c, reply+"\r\n")
		return err
	}
	fmt.Fprint(c, "220 localhost test\r\n")
	if !advertise {
		if err := exchange("EHLO ", "250 localhost"); err != nil {
			return "", err
		}
		if _, err := r.ReadLine(); !errors.Is(err, io.EOF) {
			return "", errors.New("unexpected plaintext after EHLO")
		}
		return "", nil
	}
	if err := exchange("EHLO ", "250-localhost\r\n250 STARTTLS"); err != nil {
		return "", err
	}
	if err := exchange("STARTTLS", "220 begin TLS"); err != nil {
		return "", err
	}
	secure := tls.Server(c, config)
	if err := secure.Handshake(); err != nil {
		return "", err
	}
	c = secure
	r = textproto.NewReader(bufio.NewReader(c))
	for _, step := range [][2]string{
		{"EHLO ", "250-localhost\r\n250 AUTH PLAIN"},
		{"AUTH PLAIN " + base64.StdEncoding.EncodeToString([]byte("\x00local-user\x00test-secret")), "235 ok"},
		{"MAIL FROM:<supermock@example.org>", "250 ok"}, {"RCPT TO:<alice@example.org>", "250 ok"}, {"DATA", "354 data"},
	} {
		if err := exchange(step[0], step[1]); err != nil {
			return "", err
		}
	}
	body, err := r.ReadDotBytes()
	if err != nil {
		return "", err
	}
	fmt.Fprint(c, "250 queued\r\n")
	return string(body), exchange("QUIT", "221 bye")
}

func TestInvitationSMTPDelivery(t *testing.T) {
	cert := httptest.NewTLSServer(nil)
	defer cert.Close()
	for _, mode := range []string{"trusted", "untrusted", "no-starttls"} {
		t.Run(mode, func(t *testing.T) {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			env := mailTestConfig(l.Addr().String())
			m, err := invitationMailConfig(func(k string) string { return env[k] })
			if err != nil {
				t.Fatal(err)
			}
			m.tlsConfig.RootCAs = x509.NewCertPool()
			if mode == "trusted" {
				m.tlsConfig.RootCAs.AddCert(cert.Certificate())
			}
			type result struct {
				body string
				err  error
			}
			done := make(chan result, 1)
			go func() {
				body, err := serveInvitationSMTP(l, &tls.Config{Certificates: cert.TLS.Certificates, MinVersion: tls.VersionTLS12}, mode != "no-starttls")
				done <- result{body, err}
			}()
			inv := models.Invitation{Recipient: "alice@example.org", Role: "organisation_admin", ExpiresAt: time.Now().Add(time.Hour)}
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			err = m.send(ctx, inv, "test-token")
			got := <-done
			if mode != "trusted" {
				if err == nil || got.body != "" || mode == "no-starttls" && got.err != nil {
					t.Fatalf("unsafe SMTP fallback: %v, %v", err, got.err)
				}
				return
			}
			if err != nil || got.err != nil {
				t.Fatal(err, got.err)
			}
			for _, want := range []string{"To: alice@example.org", "workspace administrator", "https://app.example.org/login#invite=test-token"} {
				if !strings.Contains(got.body, want) {
					t.Errorf("missing %s", want)
				}
			}
			if strings.Contains(got.body, "test-secret") {
				t.Fatal("SMTP password in email")
			}
		})
	}
}

type inviteMailStore struct {
	invitationStore
	digest    [32]byte
	revoked   string
	revokeErr error
}

func (*inviteMailStore) Organisation(context.Context, string) (models.Organisation, error) {
	return models.Organisation{}, nil
}
func (s *inviteMailStore) InviteMember(_ context.Context, _ int, address, role string, _ models.InvitationAccess, digest [32]byte) (models.Invitation, error) {
	s.digest = digest
	return models.Invitation{ID: "one", Recipient: address, Role: role}, nil
}
func (s *inviteMailStore) CancelInvitation(ctx context.Context, id string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.revoked = id
	return s.revokeErr
}

func TestInvitationMailResponseAndCompensation(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		status  int
		revoked string
	}{
		{"sent", 201, ""}, {"failed", 502, "one"}, {"revoke-failed", 503, "one"}, {"invalid-config", 503, ""},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			store := &inviteMailStore{}
			if tc.mode == "revoke-failed" {
				store.revokeErr = errors.New("internal db error")
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var token string
			svc := invitationService{store: store, send: func(_ context.Context, inv models.Invitation, code string) error {
				token = code
				key, err := base64.RawURLEncoding.DecodeString(token)
				if inv.Recipient != "alice@example.org" || err != nil || len(key) != 32 || sha256.Sum256(key) != store.digest {
					t.Fatal("wrong delivery")
				}
				if tc.mode == "sent" {
					return nil
				}
				cancel()
				return errors.New("smtp secret " + token)
			}}
			if tc.mode == "invalid-config" {
				svc.mailConfigError = errors.New("smtp secret")
			}
			req := httptest.NewRequest("POST", "/", strings.NewReader(`{"invitation":{"recipientEmailAddress":"alice@example.org"}}`)).WithContext(ctx)
			w := httptest.NewRecorder()
			svc.manage(w, req)
			body := w.Body.String()
			if w.Code != tc.status || store.revoked != tc.revoked || strings.Contains(body, "invitationToken") || strings.Contains(body, "secret") || token != "" && strings.Contains(body, token) {
				t.Fatalf("status=%d revoked=%q", w.Code, store.revoked)
			}
			if tc.mode == "sent" && (token == "" || !strings.Contains(body, `"delivery":"email"`)) {
				t.Fatal("missing email delivery receipt")
			}
			if tc.mode == "invalid-config" && (token != "" || store.digest != [32]byte{}) {
				t.Fatal("invalid configuration created an invitation")
			}
		})
	}
}
