package app

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/mocksign"
)

func checkWireCertificate(t *testing.T, call mappingCall, owner, reader, base, id string) {
	t.Helper()
	path := base + "/settings/certificate"
	local := "/api/v1/projects/" + id + "/settings/certificate"
	call("GET", path, "", "", 401)
	call("GET", path, reader, "", 403)
	call("PUT", path, reader, `{}`, 403)
	call("GET", path, owner, "", 404)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	encode := func(kind string, value []byte) string {
		return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: value}))
	}
	input := mocksign.Input{Public: encode("RSA PUBLIC KEY", x509.MarshalPKCS1PublicKey(&key.PublicKey)), Private: encode("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key)), Certificate: encode("CERTIFICATE", der), HMAC: "mock-private-secret"}
	body, err := json.Marshal(map[string]any{"certificate": input})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	saved := call("PUT", path, owner, string(body), 200)
	defer call("DELETE", local, owner, "", 204)
	var reply struct{ Certificate mocksign.PublicSettings }
	if json.Unmarshal([]byte(saved), &reply) != nil || !reply.Certificate.HasHMAC || reply.Certificate.Public != input.Public || reply.Certificate.Certificate != input.Certificate || strings.Contains(saved, input.HMAC) || strings.Contains(saved, "PRIVATE") || strings.Contains(saved, "rsa256PrivateKey") {
		t.Fatal("invalid public certificate response")
	}
	for _, bad := range []string{`{"certificate":{"hmacSecret":"other"}}`, strings.Replace(string(body), "RSA PRIVATE KEY", "broken", 1)} {
		if got := call("PUT", path, owner, bad, 400); strings.Contains(got, input.HMAC) || strings.Contains(got, "PRIVATE") {
			t.Fatal("sensitive error response")
		}
	}
	for _, url := range []string{path, local} {
		if got := call("GET", url, owner, "", 200); got != saved {
			t.Fatal("certificate read differs from public write response")
		}
	}
}
