package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

type cliIdentity struct {
	ID       int    `json:"id"`
	Username string `json:"user"`
	Role     string `json:"role"`
	Email    string `json:"emailAddress,omitempty"`
}

func (c *adminClient) identity(ctx context.Context) (cliIdentity, error) {
	// Only read public identity fields. /validate-token may include a session.
	var user cliIdentity
	if err := c.requestWithType(ctx, http.MethodGet, "/validate-token", nil, "", &user); err != nil {
		return cliIdentity{}, err
	}
	if user.ID < 1 || strings.TrimSpace(user.Username) == "" {
		return cliIdentity{}, errors.New("missing account identity")
	}
	return user, nil
}

func (c *adminClient) account(ctx context.Context) (cliIdentity, error) {
	user, err := c.identity(ctx)
	if err != nil {
		return cliIdentity{}, err
	}
	// /users/self redirects. Request the validated local ID directly, keeping
	// the management client's no-redirect policy for all authenticated requests.
	var profile cliIdentity
	if err = c.requestWithType(ctx, http.MethodGet, "/users/"+strconv.Itoa(user.ID), nil, "", &profile); err != nil {
		return cliIdentity{}, err
	}
	if profile.ID != user.ID || profile.Username != user.Username {
		return cliIdentity{}, errors.New("account identity changed while reading profile")
	}
	user.Email = profile.Email
	return user, nil
}

func whoamiCommand(ctx context.Context, args []string, out, diag io.Writer) error {
	fs := flag.NewFlagSet("whoami", flag.ContinueOnError)
	fs.SetOutput(diag)
	api := fs.String("api", "", "SuperMock server URL")
	var format string
	fs.StringVar(&format, "output", "text", "text or json")
	fs.StringVar(&format, "o", "text", "alias for --output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || format != "json" && format != "text" {
		return errors.New("usage: whoami [--api URL] [-o text|json]")
	}
	client, err := newAdminClient(*api)
	if err != nil {
		return err
	}
	if _, source := environmentToken(); source != "" {
		fmt.Fprintf(diag, "Using %s\n", source)
	}
	user, err := client.account(ctx)
	if err != nil {
		return err
	}
	if format == "json" {
		return json.NewEncoder(out).Encode(user)
	}
	_, err = fmt.Fprintf(out, "Username: %s\nEmail: %s\nRole: %s\n", sourceLabel(user.Username), sourceLabel(user.Email), sourceLabel(user.Role))
	return err
}

func logoutCommand(args []string, out, diag io.Writer) error {
	fs := flag.NewFlagSet("logout", flag.ContinueOnError)
	fs.SetOutput(diag)
	fs.Usage = func() { fmt.Fprintln(diag, "usage: logout (remove saved credentials, keep the API endpoint)") }
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("usage: logout")
	}
	if err := configCommand([]string{"unset", "api_token"}, nil, out, diag); err != nil {
		return err
	}
	if _, source := environmentToken(); source != "" {
		fmt.Fprintf(diag, "%s is still active\n", source)
	}
	_, err := fmt.Fprintln(out, "Removed saved SuperMock credentials.")
	return err
}
