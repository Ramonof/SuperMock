package utils

import (
	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt"
	"github.com/gorilla/mux"
)

var legacyUser, legacyPassword, jwtSecret string
var authenticator Authenticator

type Authenticator interface {
	AuthenticateUser(context.Context, string, string) (models.User, error)
}

type CurrentUserProvider interface {
	UserByID(context.Context, int) (models.User, error)
}

type ProjectAuthorizer interface {
	ProjectRole(context.Context, int, int) (string, error)
}

func ConfigureAuth(user, password, secret string) {
	legacyUser, legacyPassword, jwtSecret, authenticator = user, password, secret, nil
}

func ConfigureIdentityAuth(secret string, auth Authenticator) {
	legacyUser, legacyPassword, jwtSecret, authenticator = "", "", secret, auth
}

type ErrorMessage struct {
	Err string `json:"error"`
}

func WriteError(msg string) []byte {
	data, err := json.Marshal(ErrorMessage{msg})
	if err != nil {
		panic(err)
	}
	return data
}

type AuthRequest struct {
	User string `json:"user"`
	Pwd  string `json:"pwd"`
}

type AuthResponse struct {
	ID          int    `json:"id"`
	User        string `json:"user"`
	Role        string `json:"role"`
	Roles       []int  `json:"roles"`
	AccessToken string `json:"accessToken"`
}

func Authenticate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	var req AuthRequest
	w.Header().Set("Cache-Control", "no-store")
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid login payload", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.User) == "" || req.Pwd == "" {
		http.Error(w, "username and password are required", http.StatusBadRequest)
		return
	}

	// bcrypt only authenticates up to 72 bytes. Do not allow a longer
	// supplied password to be accepted as a matching prefix.
	if authenticator != nil && (len(req.Pwd) > 72 || len(req.User) > 80) {
		unauthorized(w, "invalid username or password")
		return
	}

	var user models.User
	if authenticator != nil {
		var err error
		user, err = authenticator.AuthenticateUser(r.Context(), req.User, req.Pwd)
		if err != nil {
			http.Error(w, "invalid username or password", http.StatusUnauthorized)
			return
		}
	} else if legacyUser != "" && legacyPassword != "" && subtle.ConstantTimeCompare([]byte(req.User), []byte(legacyUser)) == 1 && subtle.ConstantTimeCompare([]byte(req.Pwd), []byte(legacyPassword)) == 1 {
		user = models.User{ID: 1, Username: req.User, Role: "admin"}
	} else {
		http.Error(w, "invalid username or password", http.StatusUnauthorized)
		return
	}

	token, err := getIdentityToken(user)
	if err != nil {
		http.Error(w, "failed to create access token", http.StatusInternalServerError)
		return
	}
	audit.Login(r.Context(), authenticator, user.ID, user.Username)
	w.Header().Set("Authorization", "Bearer "+token)
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(responseFor(user, token))
}

func AuthMiddleware(next http.Handler) http.Handler {
	return WorkspaceAuthMiddleware(nil)(next)
}

// WorkspaceAuthMiddleware routes only after identity revalidation. Endpoints
// without an isolated handler must never run a private session against the root.
func WorkspaceAuthMiddleware(personal http.Handler) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := requestPrincipal(r)
			if !ok {
				unauthorized(w, "Invalid Authorization header")
				return
			}
			ctx := audit.WithActor(r.Context(), principal.Username)
			r = r.WithContext(context.WithValue(ctx, principalKey{}, principal))
			if principal.Workspace != "" {
				if personal == nil {
					http.Error(w, "workspace access denied", http.StatusForbidden)
					return
				}
				personal.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func currentPrincipal(ctx context.Context, claims jwt.Claims) (Principal, bool) {
	principal, ok := principalFromClaims(claims)
	if !ok {
		return Principal{}, false
	}
	var user models.User
	var err error
	if raw, linked := claims.(jwt.MapClaims)["oidc_link"]; linked {
		provider, supported := authenticator.(interface {
			UserByOIDCLink(context.Context, int, int64) (models.User, error)
		})
		value, _ := raw.(string)
		linkID, parseErr := strconv.ParseInt(value, 10, 64)
		if !supported || parseErr != nil || linkID < 1 {
			return Principal{}, false
		}
		principal.OIDCLinkID = linkID
		user, err = provider.UserByOIDCLink(ctx, principal.UserID, linkID)
	} else {
		if authenticator == nil {
			_, personal := claims.(jwt.MapClaims)["personal"]
			return principal, !personal
		}
		provider, ok := authenticator.(CurrentUserProvider)
		if !ok {
			return Principal{}, false
		}
		user, err = provider.UserByID(ctx, principal.UserID)
	}
	if err != nil || user.ID != principal.UserID || user.Username != principal.Username || user.Role != "admin" && user.Role != "user" {
		return Principal{}, false
	}
	personal, hasWorkspace := claims.(jwt.MapClaims)["personal"]
	if hasWorkspace && personal != true || hasWorkspace != (user.Workspace != "") {
		return Principal{}, false
	}
	principal.Workspace = user.Workspace
	principal.Role = user.Role
	return principal, true
}

type projectRoleKey struct{}

func ProjectRoleFromContext(ctx context.Context) string {
	role, _ := ctx.Value(projectRoleKey{}).(string)
	return role
}

func ProjectAccess(authorizer ProjectAuthorizer, next http.Handler) http.Handler {
	return projectAccessHandler(authorizer, next, false)
}

// ProjectReadAccess is reserved for read-only handlers that also accept POST searches.
func ProjectReadAccess(authorizer ProjectAuthorizer, next http.Handler) http.Handler {
	return projectAccessHandler(authorizer, next, true)
}

func projectAccessHandler(authorizer ProjectAuthorizer, next http.Handler, readOnly bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := PrincipalFromContext(r.Context())
		if !ok {
			unauthorized(w, "Invalid bearer token")
			return
		}
		if principal.Role == "admin" {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), projectRoleKey{}, "admin")))
			return
		}
		if principal.Role != "user" {
			http.Error(w, "project access denied", http.StatusForbidden)
			return
		}
		projectID, err := strconv.Atoi(mux.Vars(r)["project_id"])
		if err != nil || projectID < 1 {
			http.Error(w, "invalid project id", http.StatusBadRequest)
			return
		}
		role, err := authorizer.ProjectRole(r.Context(), principal.UserID, projectID)
		if err != nil {
			http.Error(w, "failed to verify project access", http.StatusInternalServerError)
			return
		}
		canRead := (readOnly && r.Method == http.MethodPost) || r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
		if role != "admin" && role != "write" && !(role == "read" && canRead) {
			http.Error(w, "project access denied", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), projectRoleKey{}, role)))
	})
}

func ValidateToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	principal, ok := requestPrincipal(r)
	if !ok {
		unauthorized(w, "Invalid Authorization header")
		return
	}
	user := models.User{ID: principal.UserID, Username: principal.Username, Role: principal.Role}
	if principal.APITokenID != 0 {
		// A personal token identifies its owner for CLI/MCP. It must never
		// be echoed or exchanged for a browser session.
		_ = json.NewEncoder(w).Encode(user)
		return
	}
	tokenString, _ := bearerToken(r.Header.Get("Authorization"))
	_ = json.NewEncoder(w).Encode(responseFor(user, tokenString))
}

func responseFor(user models.User, token string) AuthResponse {
	roleID := 2002
	if user.Role == "admin" {
		roleID = 2001
	}
	return AuthResponse{ID: user.ID, User: user.Username, Role: user.Role, Roles: []int{roleID}, AccessToken: token}
}

func getToken(name string) (string, error) {
	return getIdentityToken(models.User{ID: 1, Username: name, Role: "admin"})
}

func getIdentityToken(user models.User) (string, error) {
	return signSession(user, 0, time.Time{})
}

// OIDCSession issues a local session only after the caller verifies the ID
// token and resolves its issuer and subject to an existing account.
func OIDCSession(user models.User, linkID int64, expiry time.Time) (AuthResponse, error) {
	if linkID < 1 || expiry.Unix() <= time.Now().Unix() {
		return AuthResponse{}, errors.New("invalid OIDC session")
	}
	token, err := signSession(user, linkID, expiry)
	if err != nil {
		return AuthResponse{}, err
	}
	return responseFor(user, token), nil
}

func signSession(user models.User, linkID int64, expiry time.Time) (string, error) {
	if user.ID < 1 || user.Username == "" || user.Role != "admin" && user.Role != "user" || jwtSecret == "" {
		return "", errors.New("invalid user identity or JWT configuration")
	}
	now := time.Now()
	claims := jwt.MapClaims{
		"sub": strconv.Itoa(user.ID), "name": user.Username, "role": user.Role,
		"iat": now.Unix(), "exp": now.Add(12 * time.Hour).Unix(),
	}
	if user.Workspace != "" {
		claims["personal"] = true
	}
	if linkID > 0 {
		claims["oidc_link"] = strconv.FormatInt(linkID, 10)
		claims["exp"] = min(expiry.Unix(), now.Add(12*time.Hour).Unix())
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(jwtSecret))
}

// The issuer and verifier can briefly disagree after a VM clock correction.
// Apply the tolerance only to issuance, never to expiry or the not-before gate.
type accessClaims jwt.MapClaims

const issuanceSkew = 10 * time.Second

func (c accessClaims) Valid() error {
	now := jwt.TimeFunc()
	claims := jwt.MapClaims(c)
	if !claims.VerifyExpiresAt(now.Unix(), true) || !claims.VerifyNotBefore(now.Unix(), false) ||
		!claims.VerifyIssuedAt(now.Add(issuanceSkew).Unix(), true) {
		return errors.New("invalid access token timestamps")
	}
	return nil
}

func verifyToken(tokenString string) (jwt.Claims, error) {
	if jwtSecret == "" {
		return nil, errors.New("JWT secret is not configured")
	}
	var claims accessClaims
	token, err := jwt.ParseWithClaims(tokenString, &claims, func(token *jwt.Token) (interface{}, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, errors.New("unexpected signing method")
		}
		return []byte(jwtSecret), nil
	})
	if err != nil || token == nil || !token.Valid {
		if err == nil {
			err = errors.New("invalid token")
		}
		return nil, err
	}
	return jwt.MapClaims(claims), nil
}

func principalFromClaims(claims jwt.Claims) (Principal, bool) {
	mapClaims, ok := claims.(jwt.MapClaims)
	if !ok {
		return Principal{}, false
	}
	name, nameOK := mapClaims["name"].(string)
	role, roleOK := mapClaims["role"].(string)
	sub, subOK := mapClaims["sub"].(string)
	userID, err := strconv.Atoi(sub)
	if !nameOK || name == "" || !roleOK || role != "admin" && role != "user" || !subOK || err != nil || userID < 1 {
		return Principal{}, false
	}
	return Principal{UserID: userID, Username: name, Role: role}, true
}

func bearerToken(header string) (string, bool) {
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	return parts[1], true
}

func unauthorized(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write(WriteError(message))
}
