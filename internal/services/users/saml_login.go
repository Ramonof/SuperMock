package users

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/crewjam/saml"
	"github.com/gorilla/mux"
	"golang.org/x/oauth2"
)

type samlStore interface {
	loginStore
	SAMLUser(context.Context, string, string, bool) (models.User, int64, error)
}
type samlLogin struct {
	store                    samlStore
	sp                       saml.ServiceProvider
	origin, issuer, endpoint string
	provision                bool
}

const samlPath = "/api/v1/sso/saml"

func registerSAML(router *mux.Router, store loginStore) bool {
	path := os.Getenv("SUPERMOCK_SAML_IDP_METADATA")
	if path == "" {
		return false
	}
	db, ok := store.(samlStore)
	raw, err := os.ReadFile(path)
	origin := os.Getenv("SUPERMOCK_SAML_ORIGIN")
	api := os.Getenv("SUPERMOCK_SAML_API_ORIGIN")
	if api == "" {
		api = origin
	}
	var md saml.EntityDescriptor
	if !ok || err != nil || len(raw) > 2<<20 || xml.Unmarshal(raw, &md) != nil || md.EntityID == "" || len(md.EntityID) > 1000 || len(md.IDPSSODescriptors) == 0 ||
		!models.ValidIssuer(origin) || !models.ValidIssuer(api) || strings.Contains(strings.TrimPrefix(origin, "https://"), "/") || strings.Contains(strings.TrimPrefix(api, "https://"), "/") {
		log.Print("SAML disabled: check trusted IdP metadata and HTTPS origins")
		return false
	}
	metadata, _ := url.Parse(api + samlPath + "/metadata")
	acs, _ := url.Parse(api + samlPath + "/acs")
	sp := saml.ServiceProvider{EntityID: metadata.String(), MetadataURL: *metadata, AcsURL: *acs, IDPMetadata: &md, AuthnNameIDFormat: saml.UnspecifiedNameIDFormat}
	endpoint := sp.GetSSOBindingLocation(saml.HTTPRedirectBinding)
	if !models.ValidIssuer(endpoint) || !md.ValidUntil.IsZero() && !time.Now().Before(md.ValidUntil) {
		log.Print("SAML disabled: expired metadata or no trusted HTTPS Redirect endpoint")
		return false
	}
	s := &samlLogin{store: db, sp: sp, origin: origin, endpoint: endpoint, issuer: "urn:supermock:saml:" + md.EntityID, provision: os.Getenv("SUPERMOCK_SAML_AUTO_PROVISION") == "true"}
	router.HandleFunc(samlPath+"/metadata", s.handle).Methods("GET")
	router.HandleFunc(samlPath+"/acs", s.handle).Methods("POST")
	router.HandleFunc(samlPath+"/{step:start|complete}", s.handle).Methods("POST", "OPTIONS")
	return true
}

func (s *samlLogin) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	if r.Method == "GET" {
		w.Header().Set("Content-Type", "application/samlmetadata+xml")
		_ = xml.NewEncoder(w).Encode(s.sp.Metadata())
		return
	}
	if until := s.sp.IDPMetadata.ValidUntil; !until.IsZero() && !time.Now().Before(until) {
		http.Error(w, "expired IdP metadata", 503)
		return
	}
	if r.URL.Path == samlPath+"/acs" {
		s.acs(w, r)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != s.origin {
		http.Error(w, "unexpected login origin", 403)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if mux.Vars(r)["step"] == "start" {
		s.start(w, r)
		return
	}
	s.complete(w, r)
}

// The local verifier never travels to the IdP. Replicas share the same
// atomic, expiring login store as OIDC, with separate state prefixes.
func (s *samlLogin) attempt(state string) models.OIDCLogin {
	return models.OIDCLogin{Issuer: s.issuer, ClientID: s.sp.EntityID, RedirectURI: s.origin + "/login", State: "saml:request:" + state, Challenge: "saml"}
}
func (s *samlLogin) start(w http.ResponseWriter, r *http.Request) {
	req, err := s.sp.MakeAuthenticationRequest(s.endpoint, saml.HTTPRedirectBinding, saml.HTTPPostBinding)
	if err != nil {
		http.Error(w, "could not start SAML", 503)
		return
	}
	state, verifier := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	location, err := req.Redirect(state, &s.sp)
	if err != nil {
		http.Error(w, "could not redirect", 503)
		return
	}
	pending := s.attempt(state)
	pending.Nonce = oauth2.S256ChallengeFromVerifier(verifier) + ":" + req.ID
	if err = s.store.StartOIDCLogin(r.Context(), pending); err != nil {
		http.Error(w, "could not store sign-in", 503)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"authorizationUrl": location.String(), "state": state, "verifier": verifier})
}

type samlIdentity struct {
	Subject string
	Expiry  time.Time
}

func (s *samlLogin) verify(raw []byte, id string) (samlIdentity, bool) {
	a, err := s.sp.ParseXMLResponse(raw, []string{id}, s.sp.AcsURL)
	if err != nil || a == nil || a.Issuer.Value != s.sp.IDPMetadata.EntityID || a.Subject == nil || a.Subject.NameID == nil || a.Conditions == nil || len(a.Conditions.AudienceRestrictions) == 0 || len(a.AuthnStatements) == 0 {
		return samlIdentity{}, false
	}
	name := a.Subject.NameID
	if len(name.Value) > 255 || strings.TrimSpace(name.Value) == "" || name.Format == string(saml.TransientNameIDFormat) {
		return samlIdentity{}, false
	}
	expiry := a.Conditions.NotOnOrAfter
	if !expiry.After(time.Now()) {
		return samlIdentity{}, false
	}
	for _, item := range a.Subject.SubjectConfirmations {
		data := item.SubjectConfirmationData
		if data == nil || item.Method != "urn:oasis:names:tc:SAML:2.0:cm:bearer" || data.Recipient != s.sp.AcsURL.String() || data.InResponseTo != id || !data.NotOnOrAfter.After(time.Now()) {
			continue
		}
		if data.NotOnOrAfter.Before(expiry) {
			expiry = data.NotOnOrAfter
		}
		return samlIdentity{name.Value, expiry}, true
	}
	return samlIdentity{}, false
}
func (s *samlLogin) grant(state, code, challenge string) models.OIDCLogin {
	record := s.attempt(state)
	record.State = "saml:grant:" + state + ":" + code
	record.Challenge = challenge
	return record
}

func (s *samlLogin) acs(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	if r.ParseForm() != nil || len(r.PostForm["RelayState"]) != 1 || len(r.PostForm["SAMLResponse"]) != 1 || !loginToken.MatchString(r.PostForm.Get("RelayState")) {
		http.Error(w, "invalid SAML form", 400)
		return
	}
	state := r.PostForm.Get("RelayState")
	raw, err := base64.StdEncoding.DecodeString(r.PostForm.Get("SAMLResponse"))
	if err != nil {
		http.Error(w, "invalid SAML response", 400)
		return
	}
	nonce, err := s.store.ConsumeOIDCLogin(r.Context(), s.attempt(state))
	challenge, id, ok := strings.Cut(nonce, ":")
	if err != nil || !ok || id == "" {
		http.Error(w, "expired SAML request", 401)
		return
	}
	identity, ok := s.verify(raw, id)
	if !ok {
		http.Error(w, "invalid SAML assertion", 401)
		return
	}
	code := oauth2.GenerateVerifier()
	grant := s.grant(state, code, challenge)
	data, _ := json.Marshal(identity)
	grant.Nonce = string(data)
	if s.store.StartOIDCLogin(r.Context(), grant) != nil {
		http.Error(w, "could not complete SAML", 503)
		return
	}
	http.Redirect(w, r, s.origin+"/login?code="+code+"&state="+state, http.StatusSeeOther)
}
func (s *samlLogin) complete(w http.ResponseWriter, r *http.Request) {
	var input struct{ Code, State, Verifier string }
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || !loginToken.MatchString(input.Code) || !loginToken.MatchString(input.State) || !loginToken.MatchString(input.Verifier) {
		http.Error(w, "invalid response", 400)
		return
	}
	data, err := s.store.ConsumeOIDCLogin(r.Context(), s.grant(input.State, input.Code, oauth2.S256ChallengeFromVerifier(input.Verifier)))
	var identity samlIdentity
	if err != nil || json.Unmarshal([]byte(data), &identity) != nil || identity.Subject == "" || !identity.Expiry.After(time.Now()) {
		http.Error(w, "expired SAML sign-in", 401)
		return
	}
	user, link, err := s.store.SAMLUser(r.Context(), s.issuer, identity.Subject, s.provision)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "unlinked SAML identity", 403)
		return
	}
	if err != nil {
		http.Error(w, "could not access user", 503)
		return
	}
	session, err := utils.OIDCSession(user, link, identity.Expiry)
	if err != nil {
		http.Error(w, "session unavailable", 500)
		return
	}
	audit.Login(r.Context(), s.store, user.ID, user.Username)
	_ = json.NewEncoder(w).Encode(session)
}
