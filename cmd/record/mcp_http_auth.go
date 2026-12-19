package main

import (
	"bytes"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
)

type headerAuth struct {
	Type   string `yaml:"type"`
	Header string `yaml:"headerName"`
	Prefix string `yaml:"prefix"`
	Token  string `yaml:"token"`
	Env    string `yaml:"tokenEnv"`
}
type httpAuthMap map[string]headerAuth

func authDomain(u *url.URL) string {
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if port == "" || u.Scheme == "http" && port == "80" || u.Scheme == "https" && port == "443" {
		if strings.Contains(host, ":") {
			return "[" + host + "]"
		}
		return host
	}
	return net.JoinHostPort(host, port)
}

func transportHeader(key string) bool {
	switch key {
	case "Host", "Content-Length", "Transfer-Encoding", "Connection", "Upgrade", "Proxy-Authorization", "Proxy-Connection", "Trailer", "Te", "Keep-Alive":
		return true
	}
	return false
}

var authHeaderName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)
var authValue = regexp.MustCompile(`^[!-~]+$`)

func loadHTTPAuth(file, managementToken string) (httpAuthMap, error) {
	if file == "" {
		return nil, nil
	}
	var config struct {
		Authenticators httpAuthMap `yaml:"authenticators"`
	}
	data, err := readExchangeFile(file, 1<<20)
	// Parser errors can include snippets containing credentials.
	if err != nil || decodeRecorderYAML(file, data, &config) != nil || len(config.Authenticators) == 0 {
		return nil, errors.New("invalid MCP HTTP authenticator file")
	}
	result := httpAuthMap{}
	for raw, a := range config.Authenticators {
		domain := strings.ToLower(raw)
		if domain == "" || strings.ContainsAny(domain, "/*?#@ \t\r\n") || result[domain].Header != "" {
			return nil, errors.New("expected unique host or host:port authenticator keys")
		}
		a.Header = http.CanonicalHeaderKey(a.Header)
		if a.Type != "header_token" || !authHeaderName.MatchString(a.Header) || transportHeader(a.Header) || (a.Token == "") == (a.Env == "") {
			return nil, errors.New("expected header_token with a valid headerName and exactly one token or tokenEnv")
		}
		if a.Env != "" {
			a.Token = os.Getenv(a.Env)
		}
		if a.Token == managementToken || !authValue.MatchString(a.Token) || a.Prefix != "" && !authValue.MatchString(a.Prefix) {
			return nil, errors.New("invalid or unavailable HTTP credential, use a separate test token")
		}
		result[domain] = a
	}
	return result, nil
}

func (auth httpAuthMap) apply(req *http.Request, origins httpOrigins) string {
	if !origins[originKey(req.URL)] {
		return ""
	}
	a, ok := auth[authDomain(req.URL)]
	if !ok {
		return ""
	}
	if _, provided := req.Header[a.Header]; provided {
		return ""
	}
	value := a.Token
	if a.Prefix != "" {
		value = a.Prefix + " " + value
	}
	req.Header.Set(a.Header, value)
	return a.Token
}

func echoesCredential(headers http.Header, body []byte, token string) bool {
	if token == "" {
		return false
	}
	for key, values := range headers {
		if strings.Contains(key, token) {
			return true
		}
		for _, value := range values {
			if strings.Contains(value, token) {
				return true
			}
		}
	}
	return bytes.Contains(body, []byte(token))
}
