package rest

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/mocksign"
	"github.com/gorilla/mux"
)

type signingTestStore struct {
	*testStore
	signer *mocksign.Signer
}

func (s *signingTestStore) TemplateSigner(context.Context, int) (*mocksign.Signer, error) {
	if s.signer == nil {
		return nil, sql.ErrNoRows
	}
	return s.signer, nil
}
func (s *signingTestStore) SaveTemplateSigner(_ context.Context, _ int, input mocksign.Input) error {
	signer, err := mocksign.New(input)
	if err == nil {
		s.signer = signer
	}
	return err
}
func (s *signingTestStore) DeleteTemplateSigner(context.Context, int) error {
	s.signer = nil
	return nil
}

func TestSigningSettingsAndTemplates(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	input := mocksign.Input{Private: string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})),
		Certificate: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), HMAC: "testing-secret"}
	input.Public = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&key.PublicKey)}))
	store := &signingTestStore{testStore: &testStore{}}
	service := New(nil, store, store, store, store)
	settings := func(method, body string, want int) string {
		t.Helper()
		req := mux.SetURLVars(httptest.NewRequest(method, "/", strings.NewReader(body)), map[string]string{"project_id": "1"})
		w := httptest.NewRecorder()
		service.TemplateSigningSettings(w, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "PRIVATE") || strings.Contains(w.Body.String(), input.HMAC) {
			t.Fatalf("unexpected settings response %d", w.Code)
		}
		return w.Body.String()
	}
	settings("GET", "", 404)
	payload, _ := json.Marshal(map[string]any{"certificate": input})
	settings("PUT", string(payload), 204)
	settings("PUT", `{"certificate":{"rsa256PrivateKey":"bad"}}`, 400)
	settings("PUT", `{"certificate":{"unknown":"x"}}`, 400)
	if got := settings("GET", "", 200); !strings.Contains(got, "BEGIN CERTIFICATE") || !strings.Contains(got, `"hasHmacSecret":true`) {
		t.Fatal("missing public settings")
	}
	render := func(body string) string {
		t.Helper()
		stub := models.RestStub{Type: "template", Method: "GET", Name: "signed", Path: "/signed", ResponseBody: body}
		m, err := mappingFromStub(stub)
		if err != nil {
			t.Fatal(err)
		}
		stub, err = m.stub(1)
		if err != nil {
			t.Fatal(err)
		}
		store.stubs = []models.RestStub{stub}
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/signed?text=hello", nil))
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	if got := render(`{{x509Certificate}}`); got != input.Certificate {
		t.Error("PEM mismatch")
	}
	if got := render(`{{x509Certificate format="base64"}}`); got != base64.StdEncoding.EncodeToString(der) {
		t.Error("DER mismatch")
	}
	signed, err := base64.StdEncoding.DecodeString(render(`{{{sign request.query.text}}}`))
	digest := sha256.Sum256([]byte("hello"))
	if err != nil || rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], signed) != nil {
		t.Fatal("invalid RSA signature")
	}
	mac := hmac.New(sha256.New, []byte(input.HMAC))
	mac.Write([]byte("hello!"))
	if got := render(`{{#sign algorithm='hmac-sha256' encoding='hex'}}{{request.query.text}}!{{/sign}}`); got != hex.EncodeToString(mac.Sum(nil)) {
		t.Fatal("invalid HMAC")
	}
	if got := render(`{{{sign 'hello!' algorithm='hmac-sha256'}}}`); got != base64.StdEncoding.EncodeToString(mac.Sum(nil)) {
		t.Fatal("invalid Base64")
	}
	settings("DELETE", "", 204)
	settings("GET", "", 404)
}

func TestRejectInvalidSigningTemplates(t *testing.T) {
	for _, expr := range []string{`{{sign}}`, `{{sign 'data' algorithm='unknown'}}`, `{{sign 'a' 'b'}}`, `{{x509Certificate 'pem'}}`, `{{x509Certificate format='der'}}`, `{{#sign encoding='bad'}}x{{/sign}}`, `{{#sign 'value'}}x{{/sign}}`} {
		if err := ValidateMessageTemplate(expr); err == nil {
			t.Error(expr)
		}
	}
}
