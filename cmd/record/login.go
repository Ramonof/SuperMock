package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

var errSaveSession = errors.New("could not save CLI session")

func loginEndpoint(cfg cliConfig, api string) (string, error) {
	endpoint, err := cfg.endpoint(api)
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(endpoint)
	if u.Scheme != "https" && !strings.EqualFold(u.Hostname(), "localhost") && !net.ParseIP(u.Hostname()).IsLoopback() {
		return "", errors.New("login requires HTTPS or a loopback SuperMock endpoint")
	}
	return endpoint, nil
}

func loginWithPassword(ctx context.Context, endpoint, user, password string) (cliIdentity, string, error) {
	if strings.TrimSpace(user) == "" || len(user) > 80 || password == "" || len(password) > 72 {
		return cliIdentity{}, "", errors.New("expected a username and password within the SuperMock limits")
	}
	payload, err := json.Marshal(map[string]string{"user": user, "pwd": password})
	if err != nil {
		return cliIdentity{}, "", errors.New("cannot encode login")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/api/v1/login", bytes.NewReader(payload))
	if err != nil {
		return cliIdentity{}, "", errors.New("invalid login endpoint")
	}
	req.Header.Set("Content-Type", "application/json")
	client := managementHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return cliIdentity{}, "", errors.New("cannot contact SuperMock for login")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return cliIdentity{}, "", fmt.Errorf("SuperMock login failed (HTTP %d)", resp.StatusCode)
	}
	var session struct {
		cliIdentity
		AccessToken string `json:"accessToken"`
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10+1))
	if err != nil || len(raw) > 64<<10 || json.Unmarshal(raw, &session) != nil || session.ID <= 0 || session.Username == "" || !validAPIToken(session.AccessToken) {
		return cliIdentity{}, "", errors.New("invalid SuperMock login response")
	}
	// Verify the issued session before replacing any saved credential.
	admin := adminClient{base: endpoint + "/api/v1", token: session.AccessToken, client: client}
	verified, err := admin.identity(ctx)
	if err != nil || verified.ID != session.ID || verified.Username != session.Username {
		return cliIdentity{}, "", errors.New("could not verify the issued SuperMock session")
	}
	return verified, session.AccessToken, nil
}

func loginCommand(ctx context.Context, args []string, in io.Reader, out, diag io.Writer) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	fs.SetOutput(diag)
	api := fs.String("api", "", "SuperMock server URL to remember after successful login")
	user := fs.String("user", "", "use terminal login with this username instead of browser login")
	manual := fs.Bool("no-browser", false, "print the local login URL without opening it")
	if err := fs.Parse(args); err != nil {
		return err
	}
	hasUser := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "user" {
			hasUser = true
		}
	})
	if fs.NArg() != 0 || hasUser && (*manual || strings.TrimSpace(*user) == "") {
		return errors.New("usage: login [--user NAME | --no-browser] [--api URL]")
	}
	cfg, err := readCLIConfig()
	if err != nil {
		return err
	}
	endpoint, err := loginEndpoint(cfg, *api)
	if err != nil {
		return err
	}
	login := func(ctx context.Context, name, password string) (cliIdentity, error) {
		account, token, err := loginWithPassword(ctx, endpoint, name, password)
		if err != nil {
			return cliIdentity{}, err
		}
		if err = ctx.Err(); err != nil {
			return cliIdentity{}, err
		}
		next := cfg
		if *api != "" {
			next.Endpoint = endpoint
		}
		if err = next.setToken(endpoint, token); err != nil {
			return cliIdentity{}, fmt.Errorf("%w: %w", errSaveSession, err)
		}
		return account, nil
	}
	var account cliIdentity
	if *user == "" {
		open := openLoginBrowser
		if *manual {
			open = nil
		}
		account, err = runBrowserLogin(ctx, endpoint, diag, open, login)
	} else {
		password, readErr := promptCLIValue(in, diag, "Password for "+sourceLabel(*user)+" at "+endpoint+": ", true)
		if readErr != nil {
			return readErr
		}
		account, err = login(ctx, *user, password)
	}
	if err != nil {
		return err
	}
	if _, source := environmentToken(); source != "" {
		fmt.Fprintf(diag, "%s overrides the saved session\n", source)
	}
	_, err = fmt.Fprintf(out, "Logged in as %s at %s\n", sourceLabel(account.Username), endpoint)
	return err
}
