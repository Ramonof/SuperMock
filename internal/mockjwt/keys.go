// Package mockjwt issues test tokens for a single mock project. Its keys
// are independent of the credentials used by the management API.
package mockjwt

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"strconv"

	"SuperStub/internal/dbsource"
	"github.com/golang-jwt/jwt"
)

type Keys struct {
	secret  string
	private *rsa.PrivateKey
	kid     string
}

type storedKeys struct {
	Secret string
	DER    []byte
	KID    string
}

func envelopeID(project int) string { return "mock-jwt:" + strconv.Itoa(project) }

// Ephemeral returns an isolated test key pair for a single local Runner.
// The private material stays in memory and is discarded on reload.
func Ephemeral() (*Keys, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	return &Keys{private: key, kid: rand.Text(), secret: rand.Text() + rand.Text()}, nil
}

func Generate(project int) ([]byte, error) {
	if project <= 0 {
		return nil, errors.New("invalid mock project")
	}
	if err := dbsource.CheckEncryptionKey(); err != nil {
		return nil, err
	}
	var random [48]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, err
	}
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(storedKeys{
		Secret: base64.RawURLEncoding.EncodeToString(random[:32]),
		DER:    x509.MarshalPKCS1PrivateKey(private),
		KID:    base64.RawURLEncoding.EncodeToString(random[32:]),
	})
	if err != nil {
		return nil, err
	}
	return dbsource.SealPassword(envelopeID(project), string(data))
}

func Open(project int, envelope []byte) (*Keys, error) {
	raw, err := dbsource.OpenPassword(envelopeID(project), envelope)
	if err != nil {
		return nil, err
	}
	var saved storedKeys
	if json.Unmarshal([]byte(raw), &saved) != nil || len(saved.Secret) < 32 || saved.KID == "" {
		return nil, errors.New("invalid mock token keys")
	}
	private, err := x509.ParsePKCS1PrivateKey(saved.DER)
	if err != nil {
		return nil, errors.New("invalid mock signing key")
	}
	return &Keys{secret: saved.Secret, private: private, kid: saved.KID}, nil
}

func (k *Keys) Sign(algorithm string, claims map[string]any) (string, error) {
	switch algorithm {
	case "HS256":
		return jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims(claims)).SignedString([]byte(k.secret))
	case "RS256":
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims(claims))
		token.Header["kid"] = k.kid
		return token.SignedString(k.private)
	default:
		return "", errors.New("mock tokens require HS256 or RS256")
	}
}

func (k *Keys) JWKS() map[string]any {
	pub := k.private.PublicKey
	encode := base64.RawURLEncoding.EncodeToString
	return map[string]any{"keys": []map[string]string{{
		"kid": k.kid, "kty": "RSA", "alg": "RS256", "use": "sig",
		"n": encode(pub.N.Bytes()), "e": encode(big.NewInt(int64(pub.E)).Bytes()),
	}}}
}

// Settings is only for the authenticated project administration endpoint.
func (k *Keys) Settings(includeSecret bool) map[string]string {
	public := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&k.private.PublicKey)})
	result := map[string]string{"rs256PublicKeyId": k.kid, "rs256PublicKey": string(public)}
	if includeSecret {
		result["hs256Secret"] = k.secret
	}
	return result
}
