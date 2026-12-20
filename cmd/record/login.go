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
	return exchangeLogin(ctx, endpoint, "/login", map[string]string{"user": user, "pwd": password})
}

func postLogin(ctx context.Context, client *http.Client, endpoint, path string, input map[string]string, result any) error {
	payload, err := json.Marshal(input)
	if err != nil {
		return errors.New("cannot encode login")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/api/v1"+path, bytes.NewReader(payload))
	if err != nil {
		return errors.New("invalid login endpoint")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("cannot contact SuperMock for login")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if path == "/sso/cli/start" && resp.StatusCode == 404 {
			return errors.New("CLI SSO is not enabled on this server")
		}
		if path == "/sso/cli/complete" && resp.StatusCode == 403 {
			return errors.New("SSO identity is not linked to a SuperMock account")
		}
		return fmt.Errorf("SuperMock login failed (HTTP %d)", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10+1))
	if err != nil || len(raw) > 64<<10 || json.Unmarshal(raw, result) != nil {
		return errors.New("invalid SuperMock login response")
	}
	return nil
}

func exchangeLogin(ctx context.Context, endpoint, path string, input map[string]string) (cliIdentity, string, error) {
	client := managementHTTPClient()
	var session struct {
		cliIdentity
		AccessToken string `json:"accessToken"`
	}
	if err := postLogin(ctx, client, endpoint, path, input, &session); err != nil {
		return cliIdentity{}, "", err
	}
	if session.ID <= 0 || session.Username == "" || !validAPIToken(session.AccessToken) {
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
	sso := fs.Bool("sso", false, "sign in with the configured OpenID Connect provider")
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
	if fs.NArg() != 0 || hasUser && (*sso || *manual || strings.TrimSpace(*user) == "") {
		return errors.New("usage: login [--user NAME | [--sso] [--no-browser]] [--api URL]")
	}
	cfg, err := readCLIConfig()
	if err != nil {
		return err
	}
	endpoint, err := loginEndpoint(cfg, *api)
	if err != nil {
		return err
	}
	save := func(ctx context.Context, account cliIdentity, token string, err error) (cliIdentity, error) {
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
	login := func(ctx context.Context, name, password string) (cliIdentity, error) {
		account, token, err := loginWithPassword(ctx, endpoint, name, password)
		return save(ctx, account, token, err)
	}
	var account cliIdentity
	if *user == "" {
		open := openLoginBrowser
		if *manual {
			open = nil
		}
		var attempt *cliSSO
		if *sso {
			attempt, err = startCLISSO(ctx, endpoint)
			if err != nil {
				return err
			}
			attempt.complete = func(ctx context.Context, code string) (cliIdentity, error) {
				account, token, err := exchangeLogin(ctx, endpoint, "/sso/cli/complete", map[string]string{"code": code, "state": attempt.State, "verifier": attempt.Verifier})
				return save(ctx, account, token, err)
			}
		}
		account, err = runLoopbackLogin(ctx, diag, open, &browserLogin{endpoint: endpoint, login: login, sso: attempt})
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
