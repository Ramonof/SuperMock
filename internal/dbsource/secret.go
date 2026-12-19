package dbsource

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
)

var ErrKey = errors.New("configure SUPERMOCK_DB_CONNECTION_KEY with a base64-encoded 32-byte key")

func passwordCipher() (cipher.AEAD, error) {
	key, err := base64.StdEncoding.DecodeString(os.Getenv("SUPERMOCK_DB_CONNECTION_KEY"))
	if err != nil || len(key) != 32 {
		return nil, ErrKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// CheckEncryptionKey validates the local key before expensive provisioning.
func CheckEncryptionKey() error { _, err := passwordCipher(); return err }

func SealPassword(id, password string) ([]byte, error) {
	gcm, err := passwordCipher()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, []byte(password), []byte(id)), nil
}

func OpenPassword(id string, envelope []byte) (string, error) {
	gcm, err := passwordCipher()
	if err != nil {
		return "", err
	}
	if len(envelope) < gcm.NonceSize() {
		return "", errors.New("invalid stored database credential")
	}
	plain, err := gcm.Open(nil, envelope[:gcm.NonceSize()], envelope[gcm.NonceSize():], []byte(id))
	if err != nil {
		return "", errors.New("could not decrypt database credential")
	}
	return string(plain), nil
}
