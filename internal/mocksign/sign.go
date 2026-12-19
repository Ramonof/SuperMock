// Package mocksign handles test-only signing material for response templates.
// It never uses JWT, TLS listener or management credentials.
package mocksign

import (
	"bytes"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"strconv"

	"SuperStub/internal/dbsource"
)

type Input struct {
	Public      string `json:"rsa256PublicKey,omitempty"`
	Private     string `json:"rsa256PrivateKey,omitempty"`
	Certificate string `json:"x509Certificate,omitempty"`
	HMAC        string `json:"hmacSecret,omitempty"`
}

type PublicSettings struct {
	Public      string `json:"rsa256PublicKey,omitempty"`
	Certificate string `json:"x509Certificate,omitempty"`
	HasHMAC     bool   `json:"hasHmacSecret"`
}

type Signer struct {
	private *rsa.PrivateKey
	der     []byte
	secret  []byte
}

var ErrSettings = errors.New("provide an HMAC secret or a matching RSA test key and X.509 certificate")
var ErrMissing = errors.New("project signing material not configured")

func New(input Input) (*Signer, error) {
	s := &Signer{secret: []byte(input.HMAC)}
	if input.Private == "" && input.Certificate == "" && input.Public == "" {
		if input.HMAC == "" {
			return nil, ErrSettings
		}
		return s, nil
	}
	pair, err := tls.X509KeyPair([]byte(input.Certificate), []byte(input.Private))
	if err != nil {
		return nil, ErrSettings
	}
	private, ok := pair.PrivateKey.(*rsa.PrivateKey)
	if !ok || private.N.BitLen() < 2048 || private.N.BitLen() > 4096 {
		return nil, ErrSettings
	}
	if input.Public != "" {
		block, rest := pem.Decode([]byte(input.Public))
		if block == nil || len(bytes.TrimSpace(rest)) != 0 {
			return nil, ErrSettings
		}
		var pub any
		switch block.Type {
		case "RSA PUBLIC KEY":
			pub, err = x509.ParsePKCS1PublicKey(block.Bytes)
		case "PUBLIC KEY":
			pub, err = x509.ParsePKIXPublicKey(block.Bytes)
		default:
			return nil, ErrSettings
		}
		if err != nil || !private.PublicKey.Equal(pub) {
			return nil, ErrSettings
		}
	}
	s.private = private
	s.der = pair.Certificate[0]
	return s, nil
}

func (s *Signer) Public() PublicSettings {
	result := PublicSettings{HasHMAC: len(s.secret) > 0}
	if s.private != nil {
		result.Public = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&s.private.PublicKey)}))
		result.Certificate, _ = s.Certificate("pem")
	}
	return result
}

func (s *Signer) Certificate(format string) (string, error) {
	if len(s.der) == 0 {
		return "", ErrMissing
	}
	switch format {
	case "pem":
		return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.der})), nil
	case "base64":
		return base64.StdEncoding.EncodeToString(s.der), nil
	default:
		return "", errors.New("unknown certificate format")
	}
}

func (s *Signer) Sign(algorithm string, data []byte) ([]byte, error) {
	switch algorithm {
	case "rsa-sha256":
		if s.private == nil {
			return nil, ErrMissing
		}
		digest := sha256.Sum256(data)
		return rsa.SignPKCS1v15(rand.Reader, s.private, crypto.SHA256, digest[:])
	case "hmac-sha256":
		if len(s.secret) == 0 {
			return nil, ErrMissing
		}
		mac := hmac.New(sha256.New, s.secret)
		mac.Write(data)
		return mac.Sum(nil), nil
	default:
		return nil, errors.New("unknown signing algorithm")
	}
}

func envelopeID(project int) string { return "mock-signing:" + strconv.Itoa(project) }

func Seal(project int, input Input) ([]byte, error) {
	if _, err := New(input); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	return dbsource.SealPassword(envelopeID(project), string(raw))
}
func Open(project int, envelope []byte) (*Signer, error) {
	raw, err := dbsource.OpenPassword(envelopeID(project), envelope)
	if err != nil {
		return nil, err
	}
	var input Input
	if json.Unmarshal([]byte(raw), &input) != nil {
		return nil, ErrSettings
	}
	return New(input)
}
