package models

// OIDCLogin is shared by API replicas. Only the browser has the PKCE verifier.
type OIDCLogin struct {
	Issuer, ClientID, RedirectURI string
	State, Challenge, Nonce       string
}
