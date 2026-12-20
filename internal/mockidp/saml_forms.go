package mockidp

import (
	"bytes"
	"crypto/rand"
	"html/template"

	"github.com/crewjam/saml"
)

const samlHead = `<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Test SAML provider · SuperMock</title><style>
body{margin:0;font:16px/1.5 system-ui,sans-serif;color:#162b44;background:#f4f6fa}
main{max-width:36rem;margin:5vh auto;padding:2rem;background:white;border:1px solid #d5dde7;border-radius:16px}
b{color:#146356;letter-spacing:.08em;font-size:.8rem}
label,dt{font-weight:600;display:block;margin-top:1rem}dd{margin:0;overflow-wrap:anywhere}
input,textarea,button{padding:.65rem;border:1px solid #9aacc1;border-radius:.4rem;font:inherit}
input,textarea{display:block;box-sizing:border-box;width:100%;margin-top:.25rem}
button{margin-top:1rem;background:#174f9b;color:white;cursor:pointer}a{color:#174f9b}
</style></head><body><main><b>SUPERMOCK · TEST ONLY</b>`

var instructions = template.Must(template.New("instructions").Parse(samlHead + `
<h1>SAML identity provider</h1><p>Use a test service provider and fictional user data. This mock accepts unsigned sign-in requests.</p>
<dl><dt>Entity ID</dt><dd>{{.}}</dd>
<dt>Sign-in URL</dt><dd><a href="{{.}}/login">{{.}}/login</a></dd>
<dt>Service configuration</dt><dd><a href="{{.}}/metadata">Download metadata</a> or <a href="{{.}}/certificate.pem">download the signing certificate</a>.</dd></dl>
<p>Start sign-in in your test application or open the sign-in URL above. Check the destination before submitting the form.</p>
</main></body></html>`))

var samlLogin = template.Must(template.New("saml-login").Parse(samlHead + `
<h1>Test SAML sign-in</h1><p>Use a fictional address. Only send the signed response to a test application you trust.</p>
<form method="post" action="{{.Issuer}}/send-response" autocomplete="off">
<input type="hidden" name="request_id" value="{{.ID}}">
<input type="hidden" name="RelayState" value="{{.Relay}}">
<label>Post-back URL (ACS)<input type="url" name="acs" value="{{.ACS}}" placeholder="https://app.example.org/saml/acs" required></label>
<label>Service provider entity ID<input name="audience" value="{{.Audience}}" required></label>
<label>Test email<input name="email" type="email" placeholder="alex@example.org" required></label>
<label>Extra SAML attributes (XML)<textarea name="attributes" rows="4" placeholder='&lt;saml:Attribute Name="role"&gt;&lt;saml:AttributeValue&gt;reader&lt;/saml:AttributeValue&gt;&lt;/saml:Attribute&gt;'></textarea></label>
<button>Send signed response</button></form></main></body></html>`))

func samlPage(page *template.Template, data any) (Reply, error) {
	var b bytes.Buffer
	if err := page.Execute(&b, data); err != nil {
		return Reply{}, err
	}
	out := respond(200, "text/html; charset=utf-8", b.Bytes())
	out.Header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	return out, nil
}

var samlPost = template.Must(template.New("saml-post").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Return to test application</title></head>
<body><form id="result" method="post" action="{{.URL}}">
<input type="hidden" name="SAMLResponse" value="{{.SAMLResponse}}">
<input type="hidden" name="RelayState" value="{{.RelayState}}">
<button>Continue to test application</button></form>
<script nonce="{{.Nonce}}">document.getElementById('result').submit()</script></body></html>`))

func sendSAML(form saml.IdpAuthnRequestForm) (Reply, error) {
	nonce := rand.Text()
	out, err := samlPage(samlPost, struct {
		saml.IdpAuthnRequestForm
		Nonce string
	}{form, nonce})
	if err != nil {
		return Reply{}, err
	}
	out.Header.Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; frame-ancestors 'none'; base-uri 'none'")
	return out, nil
}
