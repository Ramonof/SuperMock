package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"SuperStub/internal/domain/models"
	"github.com/google/uuid"
)

//go:embed login_browser.html
var loginHTML string
var loginPage = template.Must(template.New("login").Parse(loginHTML))

func openLoginBrowser(address string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", address)
	case "darwin":
		cmd = exec.Command("open", address)
	default:
		cmd = exec.Command("xdg-open", address)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

type cliLoginFunc func(context.Context, string, string) (cliIdentity, error)

type browserLogin struct {
	endpoint, host, path string
	login                cliLoginFunc
	sso                  *cliSSO
	done                 chan loginResult
	mu                   sync.Mutex
	finished             bool
}

type browserPage struct {
	Endpoint, Title, Message, AuthorizationURL string
	Form, Failed                               bool
}

type loginResult struct {
	account cliIdentity
	err     error
}

func (b *browserLogin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	// Keep Origin on form POSTs without disclosing the one-time path.
	w.Header().Set("Referrer-Policy", "origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	if r.Host != b.host {
		http.NotFound(w, r)
		return
	}
	if b.sso != nil {
		if r.URL.EscapedPath() == models.CLICallbackPath {
			b.ssoCallback(w, r)
			return
		}
		if r.Method == "GET" && r.URL.EscapedPath() == b.path+"/finish" && r.URL.RawQuery == "" {
			b.finishSSO(w, r)
			return
		}
	}
	if r.URL.EscapedPath() != b.path || r.URL.RawQuery != "" {
		http.NotFound(w, r)
		return
	}
	page := browserPage{Endpoint: b.endpoint, Title: "Sign in to SuperMock", Message: "Verify the server address before you continue.", Form: true}
	if b.sso != nil {
		page.AuthorizationURL = b.sso.AuthorizationURL
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if r.Header.Get("Origin") != "http://"+b.host {
			http.Error(w, "invalid origin", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if r.ParseForm() != nil || len(r.PostForm["action"]) != 1 {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		if !b.mu.TryLock() {
			http.Error(w, "sign-in in progress", http.StatusConflict)
			return
		}
		defer b.mu.Unlock()
		if b.finished {
			http.Error(w, "login closed", http.StatusGone)
			return
		}
		switch r.PostForm.Get("action") {
		case "cancel":
			page.Form = false
			page.Title, page.Message = "Sign-in cancelled", "Your previous CLI settings are unchanged."
			b.finished = true
			b.done <- loginResult{err: errors.New("login cancelled")}
		case "login":
			if b.sso != nil || len(r.PostForm["user"]) != 1 || len(r.PostForm["password"]) != 1 {
				http.Error(w, "invalid form", http.StatusBadRequest)
				return
			}
			account, err := b.login(r.Context(), r.PostForm.Get("user"), r.PostForm.Get("password"))
			if errors.Is(err, errSaveSession) {
				page.Form = false
				page.Title, page.Message = "Session was not saved", "Check the CLI configuration directory and try again from the terminal."
				b.finished = true
				b.done <- loginResult{err: err}
			} else if err != nil {
				page.Failed = true
			} else {
				page.Form = false
				page.Title, page.Message = "Signed in", "The CLI is connected as "+account.Username+"."
				b.finished = true
				b.done <- loginResult{account: account}
			}
		default:
			http.Error(w, "invalid action", http.StatusBadRequest)
			return
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = loginPage.Execute(w, page)
}

func runLoopbackLogin(ctx context.Context, diag io.Writer, open func(string) error, handler *browserLogin) (cliIdentity, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	nonce, err := uuid.NewRandom()
	if err != nil {
		return cliIdentity{}, err
	}
	addr := "127.0.0.1:0"
	if handler.sso != nil {
		addr = handler.sso.address
	}
	listener, err := net.Listen("tcp4", addr)
	if err != nil {
		return cliIdentity{}, err
	}
	handler.host, handler.path, handler.done = listener.Addr().String(), "/login/"+nonce.String(), make(chan loginResult, 1)
	srv := http.Server{Handler: handler, ReadTimeout: 10 * time.Second, WriteTimeout: 50 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 8192, BaseContext: func(net.Listener) context.Context { return ctx }}
	ended := make(chan error, 1)
	go func() { ended <- srv.Serve(listener) }()
	defer func() {
		stop, release := context.WithTimeout(context.Background(), 2*time.Second)
		defer release()
		if srv.Shutdown(stop) != nil {
			_ = srv.Close()
		}
	}()
	address := "http://" + handler.host + handler.path
	fmt.Fprintf(diag, "Open this local link within five minutes to sign in to %s:\n%s\n", handler.endpoint, address)
	if open != nil {
		if err := open(address); err != nil {
			fmt.Fprintln(diag, "Could not start the browser. Open the link manually or use login --user NAME.")
		}
	}
	select {
	case result := <-handler.done:
		return result.account, result.err
	case err := <-ended:
		return cliIdentity{}, err
	case <-ctx.Done():
		return cliIdentity{}, ctx.Err()
	}
}
