package rest

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"hash"

	"github.com/htruong/go-md2"
	"golang.org/x/crypto/sha3"
)

// Legacy digests are available to mock response templates for protocol compatibility.
var templateDigests = map[string]func() hash.Hash{
	"sha-1": sha1.New, "sha-224": sha256.New224, "sha-256": sha256.New,
	"sha-384": sha512.New384, "sha-512": sha512.New,
	"sha3-224": sha3.New224, "sha3-256": sha3.New256,
	"sha3-384": sha3.New384, "sha3-512": sha3.New512,
	"md2": md2.New, "md5": md5.New,
}

func validateHashOption(key string, value any) error {
	text, ok := value.(string)
	if key == "encoding" {
		if !ok || (text != "base64" && text != "hex") {
			return errors.New("hash encoding must be hex or base64")
		}
	} else if !ok || templateDigests[text] == nil {
		return errors.New("unknown hash algorithm")
	}
	return nil
}

func validateHashOptions(call *templateHelperCall) error {
	for _, key := range []string{"algorithm", "encoding"} {
		part, ok := call.options[key]
		if !ok {
			return errors.New("hash requires algorithm and encoding")
		}
		if part.field == "constant" {
			if err := validateHashOption(key, part.constant); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *templateRenderer) hashText(call *templateHelperCall, scope []loopItem) (string, error) {
	algorithm, err := r.stringArgument(call.options["algorithm"], scope)
	if err != nil {
		return "", err
	}
	if err := validateHashOption("algorithm", algorithm); err != nil {
		return "", err
	}
	encoding, err := r.stringArgument(call.options["encoding"], scope)
	if err != nil {
		return "", err
	}
	if err := validateHashOption("encoding", encoding); err != nil {
		return "", err
	}
	input, err := r.renderBlockText(call.body, scope)
	if err != nil {
		return "", err
	}
	bytesPerStep := 1024
	if algorithm == "md2" {
		bytesPerStep = 16
	}
	r.steps += 1 + len(input)/bytesPerStep
	if r.steps > 65536 {
		return "", errors.New("hash work limit exceeded")
	}
	digest := templateDigests[algorithm]()
	digest.Write([]byte(input))
	sum := digest.Sum(nil)
	if encoding == "base64" {
		return base64.StdEncoding.EncodeToString(sum), nil
	}
	return hex.EncodeToString(sum), nil
}
