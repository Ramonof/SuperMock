package rest

import (
	"encoding/hex"
	"strings"
	"testing"
)

func TestHashingFakerWireMockRoundTrip(t *testing.T) {
	assertStringFakerKeys(t, hashingFakers, map[string]string{"Hashing": "md2 md5 sha1 sha256 sha384 sha512"})
	for name, size := range map[string]int{"md2": 16, "md5": 16, "sha1": 20, "sha256": 32, "sha384": 48, "sha512": 64} {
		key := "Hashing." + name
		first := fakerHTTPValue(t, key)
		decoded, err := hex.DecodeString(first)
		if err != nil || len(decoded) != size || first != strings.ToLower(first) {
			t.Errorf("%s generated %q", key, first)
		}
		if first == fakerHTTPValue(t, key) {
			t.Errorf("%s reused the previous value", key)
		}
	}
}
