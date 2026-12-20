package rest

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"html"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
)

func samlField(t *testing.T, page, name string) string {
	t.Helper()
	m := regexp.MustCompile(`name="` + regexp.QuoteMeta(name) + `" value="([^"]*)"`).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no field %s in %.200s", name, page)
	}
	return html.UnescapeString(m[1])
}

func TestBuiltinSAML(t *testing.T) {
	c := newBuiltinClient(t, "saml-idp")
	if home := c.send("GET", "/", "", nil, 200); !strings.Contains(home.Body.String(), "/certificate.pem") {
		t.Fatal(home.Body.String())
	}
	raw := c.send("GET", "/metadata", "", nil, 200).Body.Bytes()
	var md saml.EntityDescriptor
	if err := xml.Unmarshal(raw, &md); err != nil || md.EntityID != "http://example.com" {
		t.Fatal(err, md.EntityID)
	}
	cert := c.send("GET", "/certificate.pem", "", nil, 200).Body.Bytes()
	block, _ := pem.Decode(cert)
	if block == nil || block.Type != "CERTIFICATE" || !bytes.Contains(raw, []byte(base64.StdEncoding.EncodeToString(block.Bytes))) {
		t.Fatal("metadata signing certificate missing")
	}
	if bytes.Equal(cert, newBuiltinClient(t, "saml-idp").send("GET", "/certificate.pem", "", nil, 200).Body.Bytes()) {
		t.Fatal("key shared across projects")
	}
	acs, _ := url.Parse("https://app.example.org/acs?test=1&site=company")
	sp := saml.ServiceProvider{EntityID: "urn:example:sp", AcsURL: *acs, IDPMetadata: &md, AuthnNameIDFormat: saml.EmailAddressNameIDFormat}
	auth, err := sp.MakeAuthenticationRequest(md.EntityID+"/login", saml.HTTPRedirectBinding, saml.HTTPPostBinding)
	if err != nil {
		t.Fatal(err)
	}
	const relay = `return&to="orders"`
	target, err := auth.Redirect(relay, &sp)
	if err != nil {
		t.Fatal(err)
	}
	login := c.send("GET", target.RequestURI(), "", nil, 200).Body.String()
	fields := url.Values{}
	for _, name := range []string{"request_id", "acs", "audience", "RelayState"} {
		fields.Set(name, samlField(t, login, name))
	}
	if fields.Get("request_id") != auth.ID || fields.Get("acs") != acs.String() || fields.Get("audience") != sp.EntityID || fields.Get("RelayState") != relay {
		t.Fatal(fields)
	}
	fields.Set("email", "alice@example.org")
	fields.Set("attributes", `<saml:Attribute Name="role">
 <saml:AttributeValue>reader &amp; editor</saml:AttributeValue>
 <saml:AttributeValue>operator</saml:AttributeValue></saml:Attribute>`)
	page := c.form("/send-response", fields, 200).Body.String()
	if samlField(t, page, "RelayState") != relay || !strings.Contains(page, ".submit()") {
		t.Fatal("missing relay or POST")
	}
	buf, err := base64.StdEncoding.DecodeString(samlField(t, page, "SAMLResponse"))
	if err != nil {
		t.Fatal(err)
	}
	assertion, err := sp.ParseXMLResponse(buf, []string{auth.ID}, *acs)
	if err != nil {
		t.Fatal(err)
	}
	if assertion.Subject.NameID.Value != "alice@example.org" || assertion.Subject.NameID.Format != string(saml.EmailAddressNameIDFormat) || assertion.Issuer.Value != md.EntityID {
		t.Fatal("invalid subject or issuer")
	}
	cond := assertion.Conditions
	if cond.NotOnOrAfter.Sub(cond.NotBefore) != 6*time.Minute || cond.AudienceRestrictions[0].Audience.Value != sp.EntityID {
		t.Fatal(cond)
	}
	attrs := assertion.AttributeStatements[0].Attributes
	if len(attrs) != 2 || attrs[0].Name != "role" || attrs[0].Values[0].Value != "reader & editor" || attrs[0].Values[1].Value != "operator" || attrs[1].Name != "email" || attrs[1].Values[0].Value != "alice@example.org" {
		t.Fatal(attrs)
	}
	if _, err = sp.ParseXMLResponse(buf, []string{"different-request"}, *acs); err == nil {
		t.Fatal("accepted mismatched request ID")
	}
	t.Run("JDK", func(t *testing.T) {
		home := os.Getenv("JAVA_HOME")
		if home == "" {
			t.Skip("requires JDK 17")
		}
		dir := t.TempDir()
		doc, key := filepath.Join(dir, "response.xml"), filepath.Join(dir, "certificate.pem")
		if err := os.WriteFile(doc, buf, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(key, cert, 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(filepath.Join(home, "bin", "java"), "testdata/VerifyMockSAML.java", doc, key)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	})
}

func TestBuiltinSAMLForms(t *testing.T) {
	c := newBuiltinClient(t, "saml-idp")
	plain := `<samlp:AuthnRequest xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="_1"><saml:Issuer>https://sp.example.org</saml:Issuer></samlp:AuthnRequest>`
	v := url.Values{"SAMLRequest": {base64.StdEncoding.EncodeToString([]byte(plain))}, "RelayState": {`"><script>evil()</script>`}}
	login := c.form("/login", v, 200).Body.String()
	if strings.Contains(login, "<script>evil") || samlField(t, login, "audience") != "https://sp.example.org" {
		t.Fatal("unsafe or missing form values")
	}
	c.send("GET", "/login?SAMLRequest=invalid", "", nil, 400)
	var deflated bytes.Buffer
	z, _ := flate.NewWriter(&deflated, flate.BestSpeed)
	z.Write([]byte(plain + strings.Repeat(" ", 70000)))
	z.Close()
	c.send("GET", "/login?SAMLRequest="+url.QueryEscape(base64.StdEncoding.EncodeToString(deflated.Bytes())), "", nil, 400)
	fields := url.Values{"email": {"alice@example.org"}, "acs": {"javascript:alert(1)"}, "audience": {"urn:test"}}
	c.form("/send-response", fields, 400)
	fields.Set("acs", "https://app.example.org/callback")
	for _, a := range []string{`<saml:Attribute Name="email"><saml:AttributeValue>other</saml:AttributeValue></saml:Attribute>`, `<other/>`, `<saml:Attribute Name="role"><saml:AttributeValue><nested/></saml:AttributeValue></saml:Attribute>`, `<saml:Attribute`} {
		fields.Set("attributes", a)
		c.form("/send-response", fields, 400)
	}
}
