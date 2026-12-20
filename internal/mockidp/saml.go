package mockidp

import (
	"bytes"
	"compress/flate"
	"crypto/rand"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/crewjam/saml"
)

const (
	assertionNS = "urn:oasis:names:tc:SAML:2.0:assertion"
)

func SAMLRoute(method, path string) bool {
	switch path {
	case "/", "/metadata", "/certificate.pem":
		return method == "GET"
	case "/login":
		return method == "GET" || method == "POST"
	case "/send-response":
		return method == "POST"
	}
	return false
}

type SAML struct {
	Issuer string
	Keys   func() (*SAMLKeys, error)
}

type authnFields struct {
	XMLName  xml.Name `xml:"urn:oasis:names:tc:SAML:2.0:protocol AuthnRequest"`
	ID       string   `xml:"ID,attr"`
	Audience string   `xml:"urn:oasis:names:tc:SAML:2.0:assertion Issuer"`
	ACS      string   `xml:"AssertionConsumerServiceURL,attr"`
}

// Incoming requests only prefill the visible form. The test provider does
// not authenticate services or fetch any remote metadata.
func readAuthn(raw string, redirect bool) (authnFields, error) {
	var fields authnFields
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return fields, err
	}
	if redirect {
		reader := flate.NewReader(bytes.NewReader(data))
		defer reader.Close()
		data, err = io.ReadAll(io.LimitReader(reader, 65537))
		if err != nil || len(data) > 65536 {
			return fields, errors.New("invalid compressed SAML request")
		}
	}
	if err = xml.Unmarshal(data, &fields); err != nil {
		return fields, err
	}
	if fields.ID == "" || fields.Audience == "" || len(fields.ID) > 512 || len(fields.Audience) > 2048 {
		return fields, errors.New("invalid SAML request")
	}
	return fields, nil
}

// Rebuild only named text attributes, never copy client-supplied XML nodes
// into the signed document.
func extraAttributes(raw string) ([]saml.Attribute, error) {
	var out []saml.Attribute
	dec := xml.NewDecoder(strings.NewReader(`<root xmlns:saml="` + assertionNS + `">` + raw + `</root>`))
	var attr *saml.Attribute
	var value *strings.Builder
	depth := 0
	invalid := errors.New("expected SAML attributes with text values")
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, invalid
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 && el.Name.Local == "root" && len(out) == 0 {
				continue
			}
			if el.Name.Space != assertionNS {
				return nil, invalid
			}
			switch {
			case depth == 2 && el.Name.Local == "Attribute" && len(out) < 32:
				attr = &saml.Attribute{}
				for _, a := range el.Attr {
					if a.Name.Space != "" {
						continue
					}
					switch a.Name.Local {
					case "Name":
						attr.Name = a.Value
					case "FriendlyName":
						attr.FriendlyName = a.Value
					case "NameFormat":
						attr.NameFormat = a.Value
					}
				}
				if strings.TrimSpace(attr.Name) == "" || attr.Name == "email" {
					return nil, invalid
				}
			case depth == 3 && el.Name.Local == "AttributeValue" && attr != nil:
				value = &strings.Builder{}
			default:
				return nil, invalid
			}
		case xml.CharData:
			if value != nil {
				value.Write(el)
			} else if strings.TrimSpace(string(el)) != "" {
				return nil, invalid
			}
		case xml.EndElement:
			if depth == 3 {
				attr.Values = append(attr.Values, saml.AttributeValue{Type: "xs:string", Value: value.String()})
				value = nil
			}
			if depth == 2 {
				if len(attr.Values) == 0 {
					return nil, invalid
				}
				out = append(out, *attr)
				attr = nil
			}
			depth--
		default:
			return nil, invalid
		}
	}
	return out, nil
}

func (p SAML) Handle(r *http.Request, path string) (Reply, error) {
	if !SAMLRoute(r.Method, path) {
		return failure("invalid_request"), nil
	}
	if path == "/" {
		return samlPage(instructions, p.Issuer)
	}
	v, err := parameters(r)
	if err != nil {
		return failure("invalid_request"), nil
	}
	if path == "/login" {
		var fields authnFields
		if v.Has("SAMLRequest") {
			fields, err = readAuthn(v.Get("SAMLRequest"), r.Method == "GET")
			if err != nil {
				return failure("invalid_saml_request"), nil
			}
		}
		return samlPage(samlLogin, struct {
			authnFields
			Issuer, Relay string
		}{fields, p.Issuer, v.Get("RelayState")})
	}
	keys, err := p.Keys()
	if err != nil {
		return Reply{}, err
	}
	if path == "/certificate.pem" {
		out := respond(200, "application/x-pem-file", keys.PEM())
		out.Header.Set("Content-Disposition", `attachment; filename="certificate.pem"`)
		return out, nil
	}
	issuer, err := url.Parse(p.Issuer)
	if err != nil {
		return Reply{}, err
	}
	loginURL, err := url.Parse(p.Issuer + "/login")
	if err != nil {
		return Reply{}, err
	}
	idp := &saml.IdentityProvider{NameIDFormats: []saml.NameIDFormat{saml.EmailAddressNameIDFormat}, Signer: keys.key, Certificate: keys.cert, MetadataURL: *issuer, SSOURL: *loginURL, LoginURL: *loginURL}
	if path == "/metadata" {
		metadata := idp.Metadata()
		// This mock signs assertions but does not implement encrypted SSO.
		desc := &metadata.IDPSSODescriptors[0]
		desc.KeyDescriptors = desc.KeyDescriptors[:1]
		raw, err := xml.Marshal(metadata)
		if err != nil {
			return Reply{}, err
		}
		return respond(200, "application/samlmetadata+xml", raw), nil
	}
	user, ok := testUser(v)
	if !ok {
		return failure("invalid_email"), nil
	}
	acs, ok := callback(v.Get("acs"))
	if !ok {
		return failure("invalid_acs"), nil
	}
	audience := strings.TrimSpace(v.Get("audience"))
	if audience == "" || len(audience) > 2048 {
		return failure("invalid_audience"), nil
	}
	attrs, err := extraAttributes(v.Get("attributes"))
	if err != nil {
		return failure("invalid_attributes"), nil
	}
	attrs = append(attrs, saml.Attribute{Name: "email", Values: []saml.AttributeValue{{Type: "xs:string", Value: user.Email}}})
	now := time.Now().UTC()
	expires := now.Add(5 * time.Minute)
	requestID := v.Get("request_id")
	assertion := &saml.Assertion{
		ID: "_" + rand.Text(), Version: "2.0", IssueInstant: now, Issuer: saml.Issuer{Value: p.Issuer},
		Subject: &saml.Subject{
			NameID:               &saml.NameID{Value: user.Email, Format: "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"},
			SubjectConfirmations: []saml.SubjectConfirmation{{Method: "urn:oasis:names:tc:SAML:2.0:cm:bearer", SubjectConfirmationData: &saml.SubjectConfirmationData{InResponseTo: requestID, NotOnOrAfter: expires, Recipient: acs.String()}}},
		},
		Conditions:          &saml.Conditions{NotBefore: now.Add(-time.Minute), NotOnOrAfter: expires, AudienceRestrictions: []saml.AudienceRestriction{{Audience: saml.Audience{Value: audience}}}},
		AuthnStatements:     []saml.AuthnStatement{{AuthnInstant: now, SessionIndex: "_" + rand.Text(), AuthnContext: saml.AuthnContext{AuthnContextClassRef: &saml.AuthnContextClassRef{Value: "urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport"}}}},
		AttributeStatements: []saml.AttributeStatement{{Attributes: attrs}},
	}
	req := saml.IdpAuthnRequest{IDP: idp, Request: saml.AuthnRequest{ID: requestID}, Now: now, Assertion: assertion, RelayState: v.Get("RelayState"),
		SPSSODescriptor: &saml.SPSSODescriptor{}, ACSEndpoint: &saml.IndexedEndpoint{Binding: saml.HTTPPostBinding, Location: acs.String()}}
	form, err := req.PostBinding()
	if err != nil {
		return Reply{}, err
	}
	return sendSAML(form)
}
