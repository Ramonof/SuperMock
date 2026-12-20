package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type remoteMCP struct {
	api      string
	public   *url.URL
	client   *http.Client
	readOnly bool
	disabled map[string]bool
	oauth    mcpOAuth
}

func localMCPHost(host string) bool {
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

func remoteMCPConfig(args []string, stderr io.Writer) (*remoteMCP, string, error) {
	flags := flag.NewFlagSet("mcp serve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	listen := flags.String("listen", "127.0.0.1:8091", "HTTP listen address behind a TLS reverse proxy")
	origin := flags.String("public-url", "", "external HTTPS origin without /mcp (required outside loopback)")
	api := flags.String("api", "http://127.0.0.1:8080", "SuperMock management origin")
	s := &remoteMCP{client: managementHTTPClient(), disabled: map[string]bool{}}
	flags.Func("oauth-client", "register trusted client_id=exact_redirect_uri for OAuth with PKCE (repeatable)", s.oauth.register)
	flags.BoolVar(&s.readOnly, "read-only", false, "provide only read tools")
	flags.Func("disabled-tools", "comma-separated list of remote tools to disable", func(raw string) error {
		for _, name := range strings.Split(raw, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				return errors.New("empty tool name")
			}
			s.disabled[name] = true
		}
		return nil
	})
	if err := flags.Parse(args); err != nil {
		return nil, "", err
	}
	if flags.NArg() != 0 {
		return nil, "", errors.New("unexpected mcp serve argument")
	}
	host, _, err := net.SplitHostPort(*listen)
	if err != nil {
		return nil, "", errors.New("expected --listen host:port")
	}
	if *origin == "" {
		if !localMCPHost(host) {
			return nil, "", errors.New("a non-local listener requires --public-url https://...")
		}
		s.public = &url.URL{Scheme: "http", Host: *listen}
	} else {
		raw, err := normalizeAPI(*origin)
		if err != nil {
			return nil, "", err
		}
		s.public, _ = url.Parse(raw)
	}
	endpoint, err := normalizeAPI(*api)
	if err != nil {
		return nil, "", err
	}
	u, _ := url.Parse(endpoint)
	if u.Scheme != "https" && !localMCPHost(u.Hostname()) {
		return nil, "", errors.New("non-local management API requires HTTPS")
	}
	s.api = endpoint + "/api/v1"
	if s.public.Path != "" || s.public.Scheme != "https" && (!localMCPHost(s.public.Hostname()) || !localMCPHost(host)) {
		return nil, "", errors.New("expected --public-url HTTPS origin without path, or local loopback HTTP")
	}
	if _, err := s.tools(""); err != nil {
		return nil, "", err
	}
	return s, *listen, nil
}

func serveRemoteMCP(ctx context.Context, args []string, stderr io.Writer) error {
	s, addr, err := remoteMCPConfig(args, stderr)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	if s.public.Port() == "0" {
		s.public.Host = net.JoinHostPort(s.public.Hostname(), fmt.Sprint(ln.Addr().(*net.TCPAddr).Port))
	}
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: time.Minute, MaxHeaderBytes: 64 << 10}
	stop := make(chan struct{})
	defer close(stop)
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-ctx.Done():
			closing, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := srv.Shutdown(closing); err != nil {
				_ = srv.Close()
			}
		case <-stop:
		}
	}()
	fmt.Fprintln(stderr, "Serving MCP at", s.public.String()+"/mcp")
	err = srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		<-done
		return nil
	}
	return err
}

// Do not reuse the operator's CLI login, filesystem, recording listeners
// or HTTP credentials. Each request gets a fresh tool set and principal.
func (s *remoteMCP) tools(token string) (*mcpTools, error) {
	t := &mcpTools{
		Server:   mcp.NewServer(&mcp.Implementation{Name: "supermock", Version: cliVersion}, nil),
		admin:    &adminClient{base: s.api, client: s.client, token: token},
		disabled: maps.Clone(s.disabled), readOnly: s.readOnly,
	}
	t.managementTools()
	t.httpRequests(httpOrigins{}, nil)
	for name := range t.disabled {
		return nil, fmt.Errorf("unknown remote MCP tool %q", name)
	}
	return t, nil
}

func (s *remoteMCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !strings.EqualFold(r.Host, s.public.Host) {
		http.Error(w, "unexpected host", 403)
		return
	}
	if origins := r.Header.Values("Origin"); len(origins) > 1 || len(origins) == 1 && !strings.EqualFold(origins[0], s.public.String()) {
		http.Error(w, "unexpected origin", 403)
		return
	}
	if r.URL.Path != "/mcp" {
		if len(s.oauth.clients) > 0 && s.serveOAuth(w, r) {
			return
		}
		http.NotFound(w, r)
		return
	}
	if r.Method != "POST" && r.Method != "GET" && r.Method != "DELETE" {
		w.Header().Set("Allow", "POST, GET, DELETE")
		http.Error(w, "method not allowed", 405)
		return
	}
	if r.URL.RawQuery != "" {
		http.Error(w, "unexpected query parameters", 400)
		return
	}
	kind, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
	if len(r.Header.Values("Authorization")) != 1 || !found || !strings.EqualFold(kind, "Bearer") || !validAPIToken(token) {
		s.unauthorized(w)
		return
	}
	if strings.HasPrefix(token, mcpOAuthPrefix) {
		grant, ok := s.oauth.get(token, false)
		if !ok || grant.session == "" {
			s.unauthorized(w)
			return
		}
		token = grant.session
	}
	client := adminClient{base: s.api, client: s.client, token: token}
	if _, err := client.identity(r.Context()); err != nil {
		s.unauthorized(w)
		return
	}
	t, err := s.tools(token)
	if err != nil {
		http.Error(w, "remote MCP tools unavailable", 500)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return t.Server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	handler.ServeHTTP(w, r)
}

func (s *remoteMCP) unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="SuperMock MCP"`)
	if len(s.oauth.clients) > 0 {
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s/.well-known/oauth-protected-resource/mcp", scope="mcp"`, s.public))
	}
	http.Error(w, "valid SuperMock bearer token required", 401)
}
