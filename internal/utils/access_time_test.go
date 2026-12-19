package utils

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt"
)

func TestAccessTokenClockCorrection(t *testing.T) {
	ConfigureAuth("operator", "password", "test-secret")
	original := jwt.TimeFunc
	defer func() {
		jwt.TimeFunc = original
		ConfigureAuth("", "", "")
	}()
	const now int64 = 1800000000
	jwt.TimeFunc = func() time.Time { return time.Unix(now, 0) }
	for _, tc := range []struct {
		name   string
		claims jwt.MapClaims
		valid  bool
	}{
		{"observed clock correction", jwt.MapClaims{"iat": now + 7, "exp": now + 3600}, true},
		{"upper boundary", jwt.MapClaims{"iat": now + 10, "exp": now + 3600}, true},
		{"too far ahead", jwt.MapClaims{"iat": now + 11, "exp": now + 3600}, false},
		{"not yet valid", jwt.MapClaims{"iat": now, "nbf": now + 1, "exp": now + 3600}, false},
		{"expired", jwt.MapClaims{"iat": now - 30, "exp": now - 1}, false},
		{"missing issue time", jwt.MapClaims{"exp": now + 30}, false},
		{"missing expiry", jwt.MapClaims{"iat": now}, false},
		{"invalid issue time", jwt.MapClaims{"iat": "bad", "exp": now + 30}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			token := jwt.NewWithClaims(jwt.SigningMethodHS256, tc.claims)
			signed, err := token.SignedString([]byte("test-secret"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = verifyToken(signed); (err == nil) != tc.valid {
				t.Fatalf("valid=%v, err=%v", tc.valid, err)
			}
			wrongKey, err := token.SignedString([]byte("different-secret"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = verifyToken(wrongKey); err == nil {
				t.Fatal("incorrect signature accepted")
			}
		})
	}
}
