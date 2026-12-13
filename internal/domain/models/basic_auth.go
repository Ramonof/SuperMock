package models

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type BasicAuthCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// ParseBasicAuthCredentials distinguishes an omitted matcher from an incomplete one.
func ParseBasicAuthCredentials(data json.RawMessage) (*BasicAuthCredentials, error) {
	if data == nil {
		return nil, nil
	}
	var input struct {
		Username *string `json:"username"`
		Password *string `json:"password"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&input); err != nil || input.Username == nil || input.Password == nil {
		return nil, errors.New("basicAuthCredentials requires string username and password fields")
	}
	control := func(r rune) bool { return r < 32 || r == 127 }
	if strings.Contains(*input.Username, ":") || strings.ContainsFunc(*input.Username, control) || strings.ContainsFunc(*input.Password, control) {
		return nil, errors.New("invalid Basic authentication credentials")
	}
	return &BasicAuthCredentials{*input.Username, *input.Password}, nil
}

func (c *BasicAuthCredentials) MatchesRequest(r *http.Request) bool {
	if len(r.Header.Values("Authorization")) != 1 {
		return false
	}
	user, pass, ok := r.BasicAuth()
	if !ok {
		return false
	}
	matchUser := subtle.ConstantTimeCompare([]byte(user), []byte(c.Username))
	matchPass := subtle.ConstantTimeCompare([]byte(pass), []byte(c.Password))
	return matchUser&matchPass == 1
}
