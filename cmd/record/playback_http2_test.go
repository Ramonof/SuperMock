package main

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPlaybackHTTP2(t *testing.T) {
	for _, tc := range []struct {
		name       string
		args       []string
		plain, tls bool
	}{
		{"both", nil, true, true},
		{"tls", []string{"--disable-http2-plain"}, false, true},
		{"plain", []string{"--disable-http2-tls"}, true, false},
		{"http1", []string{"--disable-http2-tls", "--disable-http2-plain"}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) { checkPlaybackHTTP2(t, false, tc.args, tc.plain, tc.tls) })
	}
}

func TestRunnerExtensionsHTTP2(t *testing.T) {
	checkPlaybackHTTP2(t, true, nil, true, true)
}

func checkPlaybackHTTP2(t *testing.T, java bool, flags []string, plainH2, tlsH2 bool) {
	t.Helper()
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  plain: {port: -1}\n  secure: {https: {port: -1}}\n")
	for _, name := range []string{"plain", "secure"} {
		writePlayback(t, dir, name+"/stub-mappings.yaml", `mappings:
  - request: {method: POST, url: /reset}
    response: {fault: CONNECTION_RESET_BY_PEER}
  - request: {method: GET, url: /slow}
    response: {body: delivered, chunkedDribbleDelay: {numberOfChunks: 3, totalDuration: 24}}
  - request: {method: GET, url: /ok}
    response: {body: ok}
`)
	}
	cert := filepath.Join(dir, "localhost.pem")
	flags = append(flags, "--tls-cert-out", cert)
	var plain, secure string
	if java {
		_, routes := startExtensionFixture(t, dir, flags...)
		plain, secure = routes["Serving plain"], routes["Serving secure"]
	} else {
		routes := startPlayback(t, 2, append([]string{"--wiremock-dir", dir}, flags...)...)
		plain, secure = routes["plain"], routes["secure (TLS)"]
	}
	roots := x509.NewCertPool()
	pem, err := os.ReadFile(cert)
	if err != nil || !roots.AppendCertsFromPEM(pem) {
		t.Fatal("certificate not exported", err)
	}
	check := func(url string, allowH1, allowH2 bool, want int) {
		t.Helper()
		protocols := new(http.Protocols)
		protocols.SetHTTP1(allowH1)
		protocols.SetHTTP2(allowH2)
		protocols.SetUnencryptedHTTP2(allowH2 && !allowH1)
		transport := &http.Transport{Protocols: protocols, TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, DisableCompression: true}
		client := http.Client{Transport: transport, Timeout: 3 * time.Second}
		defer client.CloseIdleConnections()
		if want == 2 {
			// Prime the connection, reset one stream, then prove that the
			// transport did not need a new TCP connection for the next call.
			var conn net.Conn
			for _, path := range []string{"/ok", "/reset", "/ok"} {
				method := "GET"
				if path == "/reset" {
					method = "POST"
				}
				req, err := http.NewRequest(method, url+path, nil)
				if err != nil {
					t.Fatal(err)
				}
				trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
					if conn == nil {
						conn = info.Conn
					} else if info.Conn != conn || !info.Reused {
						t.Error("reset closed HTTP/2 connection")
					}
				}}
				res, err := client.Do(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
				if res != nil {
					_, _ = io.Copy(io.Discard, res.Body)
					res.Body.Close()
				}
				if path == "/reset" {
					if err == nil {
						t.Fatal("stream did not reset")
					}
				} else if err != nil || res.StatusCode != 200 || res.ProtoMajor != 2 || conn == nil {
					t.Fatal(path, err)
				}
			}
		}
		for _, pair := range [][2]string{{"/slow", "delivered"}, {"/ok", "ok"}} {
			res, err := client.Get(url + pair[0])
			if want == 0 {
				if err == nil {
					res.Body.Close()
					t.Fatal("h2c accepted despite disable flag", res.Proto)
				}
				return
			}
			if err != nil {
				t.Fatal(url, err)
			}
			b, err := io.ReadAll(res.Body)
			res.Body.Close()
			if err != nil || res.ProtoMajor != want || res.StatusCode != 200 || string(b) != pair[1] || want == 2 && len(res.TransferEncoding) > 0 {
				t.Fatal(url, res.Proto, res.StatusCode, string(b), res.TransferEncoding, err)
			}
			if url == secure && want == 2 && (res.TLS == nil || res.TLS.NegotiatedProtocol != "h2") {
				t.Fatal("missing ALPN")
			}
		}
	}
	check(plain, true, false, 1)
	check(secure, true, false, 1)
	if plainH2 {
		check(plain, false, true, 2)
	} else {
		check(plain, false, true, 0)
	}
	if tlsH2 {
		check(secure, true, true, 2)
	} else {
		check(secure, true, true, 1)
	}
}

func TestPlaybackHTTP2Defaults(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n")
	writePlayback(t, dir, "shop/stub-mappings.yaml", "mappings: []")
	t.Setenv("WMC_RUN_WIREMOCK_DIR", dir)
	t.Setenv("WMC_RUN_DISABLE_HTTP2_PLAIN", "true")
	t.Setenv("WMC_RUN_DISABLE_HTTP2_TLS", "false")
	plan, err := (modeRequest{Mode: "serve", Config: map[string]string{"disable-http2-tls": "true"}}).prepare(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	p := plan.services[0].playbackProtocols
	if !p.HTTP1() || p.HTTP2() || p.UnencryptedHTTP2() {
		t.Fatal(p)
	}
	if _, err := (modeRequest{Mode: "record-many", Config: map[string]string{"disable-http2-tls": "false"}}).prepare(io.Discard); err == nil {
		t.Fatal("expected serve only")
	}
}
