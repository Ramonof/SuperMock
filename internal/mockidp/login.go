package mockidp

import (
	"bytes"
	"crypto/rand"
	"html/template"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// The mock asks for synthetic profile attributes only. The form submits
// to its own endpoint, never to a URL from a client or identity provider.
var login = template.Must(template.New("login").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Test sign-in · SuperMock</title>
<style>
body{margin:0;background:#f4f6fa;color:#172d45;font:16px/1.5 system-ui,sans-serif}
main{max-width:28rem;margin:6vh auto;background:white;padding:2rem;border:1px solid #d5dde7;border-radius:15px}
b{font-size:.8rem;color:#146356;letter-spacing:.08em}h1{font-size:1.7rem;line-height:1.2}
label{display:block;font-weight:500;margin:1rem 0}input,button{font:inherit;padding:.6rem .8rem;border:1px solid #aebbc9;border-radius:.4rem}
input{box-sizing:border-box;width:100%;margin-top:.25rem}button{background:#174f9b;color:white;cursor:pointer}
button+button{background:white;color:#174f9b}code{overflow-wrap:anywhere}p{color:#41586c}
</style></head>
<body><main><b>SUPERMOCK · TEST ONLY</b><h1>{{if .Device}}Connect a test device{{else}}Sign in to {{.Client}}{{end}}</h1>
<p>Use a fictional identity. No password is required.</p>
{{if .Redirect}}<p>Return to <code>{{.Redirect}}</code></p>{{end}}
<form method="post" autocomplete="off">
{{if .Device}}<label>Device code<input name="user_code" required value="{{.Code}}"></label>{{else}}<input type="hidden" name="interaction" value="{{.Code}}">{{end}}
<label>Test email<input type="email" name="email" required maxlength="254" placeholder="alex@example.org"></label>
<label>Given name<input name="given_name" maxlength="120"></label>
<label>Family name<input name="family_name" maxlength="120"></label>
<button name="decision" value="allow">Continue</button>
<button name="decision" value="deny" formnovalidate>Cancel</button>
</form></main></body></html>`))

func loginPage(v url.Values, device bool) (Reply, error) {
	var b bytes.Buffer
	code := v.Get("interaction")
	if device {
		code = v.Get("user_code")
	}
	err := login.Execute(&b, struct {
		Device                 bool
		Client, Redirect, Code string
	}{device, v.Get("client_id"), v.Get("redirect_uri"), code})
	if err != nil {
		return Reply{}, err
	}
	out := respond(200, "text/html; charset=utf-8", b.Bytes())
	out.Header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	return out, nil
}

func testUser(v url.Values) (profile, bool) {
	u := profile{strings.TrimSpace(v.Get("email")), v.Get("given_name"), v.Get("family_name")}
	a, err := mail.ParseAddress(u.Email)
	return u, err == nil && a.Address == u.Email && len(u.Email) <= 254 && len(u.Given) <= 120 && len(u.Family) <= 120
}

func callback(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || strings.ContainsAny(raw, "#\\\r\n") || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || q.Has("code") || q.Has("state") || q.Has("error") {
		return nil, false
	}
	return u, true
}

var challengePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{43}$`)

func (p OIDC) authorize(r *http.Request, v url.Values) (Reply, error) {
	if r.Method == "GET" {
		if v.Get("response_type") != "code" {
			return failure("unsupported_response_type"), nil
		}
		client, redirect := v.Get("client_id"), v.Get("redirect_uri")
		if _, ok := callback(redirect); !ok || client == "" || len(client) > 512 {
			return failure("invalid_request"), nil
		}
		challenge := v.Get("code_challenge")
		if (v.Has("code_challenge") || v.Has("code_challenge_method")) && (!challengePattern.MatchString(challenge) || v.Get("code_challenge_method") != "S256") {
			return failure("invalid_request"), nil
		}
		g := grant{Issuer: p.Issuer, Client: client, Redirect: redirect, Scope: v.Get("scope"), Nonce: v.Get("nonce"), Challenge: challenge, State: v.Get("state")}
		if v.Get("access_type") == "offline" && !slices.Contains(strings.Fields(g.Scope), "offline_access") {
			g.Scope = strings.TrimSpace(g.Scope + " offline_access")
		}
		return p.transact(func(s sessions) (Reply, error) {
			v.Set("interaction", s.put(g, "login", 600))
			return loginPage(v, false)
		})
	}
	return p.transact(func(s sessions) (Reply, error) {
		key := digest(v.Get("interaction"))
		g := s[key]
		dest, ok := callback(g.Redirect)
		if g.Kind != "login" || g.Issuer != p.Issuer || !ok {
			return failure("invalid_request"), nil
		}
		q := dest.Query()
		if g.State != "" {
			q.Set("state", g.State)
		}
		if v.Get("decision") == "deny" {
			q.Set("error", "access_denied")
		} else {
			u, valid := testUser(v)
			if !valid {
				return failure("invalid_request"), nil
			}
			g.User = u
			g.State = ""
			q.Set("code", s.put(g, "code", 300))
		}
		delete(s, key)
		dest.RawQuery = q.Encode()
		out := respond(303, "text/plain", nil)
		out.Header.Set("Location", dest.String())
		return out, nil
	})
}

func (p OIDC) deviceCode(s sessions, v url.Values) Reply {
	if v.Get("client_id") == "" {
		return failure("invalid_request")
	}
	raw := strings.ToUpper(rand.Text()[:10])
	code := raw[:5] + "-" + raw[5:]
	g := grant{Issuer: p.Issuer, Client: v.Get("client_id"), Scope: v.Get("scope"), UserCode: code}
	target := p.Issuer + "/device"
	return jsonReply(200, object{"device_code": s.put(g, "device", 600), "user_code": code, "verification_uri": target, "verification_url": target, "verification_uri_complete": target + "?user_code=" + code, "expires_in": 600, "interval": 5})
}

func (p OIDC) approveDevice(s sessions, v url.Values) Reply {
	code := strings.ToUpper(strings.TrimSpace(v.Get("user_code")))
	if code == "" {
		return failure("invalid_request")
	}
	for key, g := range s {
		if g.Kind != "device" || g.Issuer != p.Issuer || g.UserCode != code {
			continue
		}
		g.UserCode = ""
		if v.Get("decision") == "deny" {
			g.Denied = true
			s[key] = g
			return respond(200, "text/plain", []byte("Test device access denied."))
		}
		u, valid := testUser(v)
		if !valid {
			return failure("invalid_request")
		}
		g.User = u
		s[key] = g
		return respond(200, "text/plain", []byte("Test device connected. You may close this page."))
	}
	return failure("invalid_request")
}
