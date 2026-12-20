package mockidp

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"strconv"
	"time"

	"SuperStub/internal/dbsource"
)

// SAML uses a separate test key, never the OIDC, TLS or workspace login key.
type SAMLKeys struct {
	key  *rsa.PrivateKey
	cert *x509.Certificate
}

func NewSAMLKeys() (*SAMLKeys, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	return certificate(key)
}

func certificate(key *rsa.PrivateKey) (*SAMLKeys, error) {
	// The self-signed test certificate must be identical on each replica.
	hash := sha256.Sum256(x509.MarshalPKCS1PublicKey(&key.PublicKey))
	cert := &x509.Certificate{
		SerialNumber: new(big.Int).SetBytes(hash[:16]),
		Subject:      pkix.Name{CommonName: "SuperMock SAML test identity provider"},
		NotBefore:    time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC),
		SignatureAlgorithm: x509.SHA256WithRSA, KeyUsage: x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	public, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &SAMLKeys{key: key, cert: public}, nil
}

func (k *SAMLKeys) PEM() []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: k.cert.Raw})
}
func (k *SAMLKeys) Seal(project int) ([]byte, error) {
	return dbsource.SealPassword("mock-saml:"+strconv.Itoa(project), base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(k.key)))
}
func OpenSAMLKeys(project int, envelope []byte) (*SAMLKeys, error) {
	raw, err := dbsource.OpenPassword("mock-saml:"+strconv.Itoa(project), envelope)
	if err != nil {
		return nil, err
	}
	der, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, err
	}
	key, err := x509.ParsePKCS1PrivateKey(der)
	if err != nil {
		return nil, err
	}
	return certificate(key)
}
