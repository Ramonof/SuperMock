package rest

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func writeRecordingFile(t *testing.T, path string, data []byte) string {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func clientIdentity(t *testing.T, dir string) *x509.CertPool {
	t.Helper()
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "recording-client"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, private)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	writeRecordingFile(t, filepath.Join(dir, "client.pem"), data)
	writeRecordingFile(t, filepath.Join(dir, "client.key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}))
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(data)
	return roots
}

func TestRecordingMTLSAndScopedTrust(t *testing.T) {
	dir := t.TempDir()
	clients := clientIdentity(t, dir)
	server := func(mode tls.ClientAuthType) *httptest.Server {
		s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if len(r.TLS.PeerCertificates) == 0 {
				w.Write([]byte("anonymous"))
				return
			}
			w.Write([]byte(r.TLS.PeerCertificates[0].Subject.CommonName))
		}))
		s.TLS = &tls.Config{ClientAuth: mode, ClientCAs: clients, MinVersion: tls.VersionTLS12}
		s.StartTLS()
		t.Cleanup(s.Close)
		return s
	}
	strict := server(tls.RequireAndVerifyClientCert)
	other := server(tls.VerifyClientCertIfGiven)
	writeRecordingFile(t, filepath.Join(dir, "server.pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: strict.Certificate().Raw}))
	profiles := []recordingTLSProfile{
		{ProjectID: 1, Origin: strict.URL, CertFile: "client.pem", KeyFile: "client.key", CAFile: "server.pem"},
		{ProjectID: 2, Origin: strict.URL, CAFile: "server.pem"},
		{ProjectID: 1, Origin: other.URL, CAFile: "server.pem"},
		{ProjectID: 3, Origin: strict.URL, CertFile: "client.pem", KeyFile: "client.key", CAFile: "client.pem"},
	}
	config, err := json.Marshal(profiles)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SUPERMOCK_RECORDING_ORIGINS", strict.URL+","+other.URL)
	t.Setenv("SUPERMOCK_RECORDING_TLS_FILE", writeRecordingFile(t, filepath.Join(dir, "tls.json"), config))
	store := &recordingTestStore{testStore: &testStore{}, session: models.ProxyRecording{ID: 11, Target: strict.URL}}
	s := New(nil, store, store, store, store)
	request := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.ServeStub(w, httptest.NewRequest("GET", "/projects/1/probe", nil))
		return w
	}
	if w := request(); w.Code != 200 || w.Body.String() != "recording-client" {
		t.Fatal(w.Code, w.Body.String())
	}
	cert, err := os.ReadFile(filepath.Join(dir, "client.pem"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile(filepath.Join(dir, "client.key"))
	if err != nil {
		t.Fatal(err)
	}
	local := LocalRecordingTarget{URL: strict.URL, CertFile: writeRecordingFile(t, filepath.Join(dir, "combined.pem"), append(cert, key...)), CAFile: filepath.Join(dir, "server.pem")}
	savedLocal := false
	handler, err := local.Handler(func(_ context.Context, _ string, data []byte) (string, error) {
		savedLocal = json.Valid(data)
		return "created", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	reply := httptest.NewRecorder()
	handler.ServeHTTP(reply, httptest.NewRequest("GET", "/local", nil))
	if reply.Code != 200 || reply.Body.String() != "recording-client" || !savedLocal {
		t.Fatal(reply.Code, reply.Body.String())
	}
	for _, tc := range []struct {
		project int
		origin  string
		status  int
		body    string
	}{
		{2, strict.URL, 502, ""},         // trusted server, no client identity
		{3, strict.URL, 502, ""},         // client identity present, untrusted server
		{1, other.URL, 200, "anonymous"}, // same client CA requested at a different origin
	} {
		w := httptest.NewRecorder()
		s.recordExchange(w, httptest.NewRequest("GET", "/else", nil), tc.project, models.ProxyRecording{Target: tc.origin}, requestTarget{path: "/else", full: "/else"})
		if w.Code != tc.status || tc.body != "" && w.Body.String() != tc.body {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
	store.session = models.ProxyRecording{}
	strict.Close()
	if w := request(); w.Code != 200 || w.Body.String() != "recording-client" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestInvalidRecordingTLSFileRejectsStartAndResume(t *testing.T) {
	const origin = "https://recorder.example"
	dir := t.TempDir()
	t.Setenv("SUPERMOCK_RECORDING_ORIGINS", origin)
	path := filepath.Join(dir, "tls.json")
	t.Setenv("SUPERMOCK_RECORDING_TLS_FILE", path)
	for _, data := range []string{"null", "[] []",
		`[{"projectId":1,"origin":"https://recorder.example","keyFile":"only-key.pem"}]`,
		`[{"projectId":1,"origin":"https://recorder.example","caFile":"missing.pem"}]`,
		`[{"projectId":1,"origin":"https://recorder.example","insecureSkipVerify":true}]`,
		`[{"projectId":1,"origin":"https://unknown.example","caFile":"ca.pem"}]`,
	} {
		writeRecordingFile(t, path, []byte(data))
		store := &recordingTestStore{testStore: &testStore{}, session: models.ProxyRecording{ID: 11, Target: origin}}
		s := New(nil, store, store, store, store)
		w := httptest.NewRecorder()
		s.ManageProxyRecording(w, mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(`{"target":"https://recorder.example"}`)), map[string]string{"project_id": "1"}))
		if w.Code != 503 {
			t.Fatal(data, w.Code)
		}
		w = httptest.NewRecorder()
		s.ServeStub(w, httptest.NewRequest("GET", "/projects/1/probe", nil))
		if w.Code != 503 || len(store.saved) != 0 {
			t.Fatal(data, w.Code)
		}
	}
}
