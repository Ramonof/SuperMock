package utils

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"

	"SuperStub/internal/domain/models"
)

const apiTokenPrefix = "sm_pat_"

func NewAPIToken() (string, [32]byte, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", [32]byte{}, err
	}
	token := apiTokenPrefix + base64.RawURLEncoding.EncodeToString(raw[:])
	return token, sha256.Sum256([]byte(token)), nil
}

func requestPrincipal(r *http.Request) (Principal, bool) {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return Principal{}, false
	}
	fields := strings.Fields(values[0])
	if len(fields) != 2 {
		return Principal{}, false
	}
	scheme, token := fields[0], fields[1]
	bearer := strings.EqualFold(scheme, "Bearer")
	if strings.HasPrefix(token, apiTokenPrefix) && (bearer || strings.EqualFold(scheme, "Token")) {
		store, ok := authenticator.(interface {
			APITokenOwner(context.Context, [32]byte) (models.APITokenOwner, error)
		})
		if !ok || len(token) != len(apiTokenPrefix)+43 {
			return Principal{}, false
		}
		owner, err := store.APITokenOwner(r.Context(), sha256.Sum256([]byte(token)))
		if err != nil || owner.TokenID <= 0 || owner.ID <= 0 || owner.Username == "" || owner.Role != "admin" && owner.Role != "user" {
			return Principal{}, false
		}
		return Principal{Workspace: owner.Workspace, UserID: owner.ID, Username: owner.Username, Role: owner.Role, OIDCLinkID: owner.LinkID, APITokenID: owner.TokenID}, true
	}
	if !bearer {
		return Principal{}, false
	}
	claims, err := verifyToken(token)
	if err != nil {
		return Principal{}, false
	}
	return currentPrincipal(r.Context(), claims)
}
