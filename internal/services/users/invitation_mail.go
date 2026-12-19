package users

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"

	"SuperStub/internal/domain/models"
)

type invitationMailer struct {
	addr, from, origin, username, password string
	tlsConfig                              *tls.Config
}

func invitationMailConfig(getenv func(string) string) (*invitationMailer, error) {
	m := &invitationMailer{
		addr:     getenv("SUPERMOCK_INVITE_SMTP_ADDR"),
		from:     getenv("SUPERMOCK_INVITE_SMTP_FROM"),
		origin:   getenv("SUPERMOCK_INVITE_PUBLIC_URL"),
		username: getenv("SUPERMOCK_INVITE_SMTP_USERNAME"),
		password: getenv("SUPERMOCK_INVITE_SMTP_PASSWORD"),
	}
	if *m == (invitationMailer{}) {
		return nil, nil
	}
	host, port, err := net.SplitHostPort(m.addr)
	p, portErr := strconv.ParseUint(port, 10, 16)
	origin, urlErr := url.Parse(m.origin)
	if err != nil || host == "" || portErr != nil || p == 0 || !validContactAddress(m.from) ||
		(m.username == "") != (m.password == "") ||
		urlErr != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
		(origin.Path != "" && origin.Path != "/") || strings.ContainsAny(m.origin, "?#") {
		return nil, errors.New("invalid invitation mail configuration")
	}
	m.origin = "https://" + origin.Host
	m.tlsConfig = &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	return m, nil
}

func (m *invitationMailer) send(ctx context.Context, inv models.Invitation, token string) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", m.addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	c, err := smtp.NewClient(conn, m.tlsConfig.ServerName)
	if err != nil {
		return err
	}
	if ok, _ := c.Extension("STARTTLS"); !ok {
		return errors.New("invitation mail requires STARTTLS")
	}
	if err := c.StartTLS(m.tlsConfig); err != nil {
		return err
	}
	if m.username != "" {
		if err := c.Auth(smtp.PlainAuth("", m.username, m.password, m.tlsConfig.ServerName)); err != nil {
			return err
		}
	}
	if err := c.Mail(m.from); err != nil {
		return err
	}
	if err := c.Rcpt(inv.Recipient); err != nil {
		return err
	}
	body, err := c.Data()
	if err != nil {
		return err
	}
	role := "member"
	if inv.Role == "organisation_admin" {
		role = "administrator"
	}
	_, err = fmt.Fprintf(body, "From: %s\r\nTo: %s\r\nDate: %s\r\nSubject: Your SuperMock invitation\r\n"+
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n"+
		"You have been invited to join SuperMock as a workspace %s.\r\n"+
		"Open this single-use link in a signed-out browser before %s:\r\n\r\n%s/login#invite=%s\r\n\r\n"+
		"Do not forward this email. If you did not expect it, ignore it.\r\n",
		m.from, inv.Recipient, time.Now().UTC().Format(time.RFC1123Z), role, inv.ExpiresAt.UTC().Format(time.RFC1123), m.origin, token)
	if err != nil {
		return err
	}
	// A successful response to DATA confirms receipt even if QUIT fails.
	if err := body.Close(); err != nil {
		return err
	}
	_ = c.Quit()
	return nil
}
