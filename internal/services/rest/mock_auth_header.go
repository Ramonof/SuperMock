package rest

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
	"golang.org/x/net/http/httpguts"
)

func validCredentialHeader(header string) bool {
	if !httpguts.ValidHeaderFieldName(header) || len(header) > 255 {
		return false
	}
	switch http.CanonicalHeaderKey(header) {
	case "Host", "Content-Length", "Transfer-Encoding", "Trailer", "Connection", "Upgrade", "Proxy-Connection", "Te", "Expect":
		return false
	}
	return true
}

func headerCredentialID(project int, header string) string {
	return "mock-auth:header:" + strconv.Itoa(project) + ":" + header
}

func (input mockAuthInput) headerSettings(project int) (models.MockAuth, error) {
	var matcher models.StringMatcher
	if input.Username != "" || input.Password != "" || !validCredentialHeader(input.Header) ||
		json.Unmarshal(input.Matcher, &matcher) != nil || matcher.Absent != nil || matcher.EqualTo != nil && strings.TrimSpace(*matcher.EqualTo) == "" {
		return models.MockAuth{}, errors.New("invalid header matcher")
	}
	header := http.CanonicalHeaderKey(input.Header)
	sealed, err := dbsource.SealPassword(headerCredentialID(project, header), string(input.Matcher))
	if err != nil {
		return models.MockAuth{}, err
	}
	return models.MockAuth{Kind: "header", Header: header, Secret: base64.StdEncoding.EncodeToString(sealed)}, nil
}

func matchesCredentialHeader(r *http.Request, project int, auth models.MockAuth) (bool, error) {
	sealed, err := base64.StdEncoding.DecodeString(auth.Secret)
	if err != nil {
		return false, err
	}
	raw, err := dbsource.OpenPassword(headerCredentialID(project, auth.Header), sealed)
	if err != nil {
		return false, err
	}
	var matcher models.StringMatcher
	if err = json.Unmarshal([]byte(raw), &matcher); err != nil {
		return false, err
	}
	values := r.Header.Values(auth.Header)
	// Never accept missing, blank or ambiguous credentials, even with negated rules.
	if len(values) != 1 || strings.TrimSpace(values[0]) == "" {
		return false, nil
	}
	if matcher.EqualTo != nil && !matcher.CaseInsensitive {
		return subtle.ConstantTimeCompare([]byte(values[0]), []byte(*matcher.EqualTo)) == 1, nil
	}
	conditions := models.RequestConditions{Headers: map[string]models.StringMatcher{auth.Header: matcher}}
	return conditions.MatchesRequestFields(r), nil
}
