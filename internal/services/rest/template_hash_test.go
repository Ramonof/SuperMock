package rest

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestHashAlgorithms(t *testing.T) {
	for algorithm, want := range map[string]string{
		"md2":      "da853b0d3f88d99b30283a69e6ded6bb",
		"sha-1":    "a9993e364706816aba3e25717850c26c9cd0d89d",
		"sha-224":  "23097d223405d8228642a477bda255b32aadbce4bda0b3f7e36c9da7",
		"sha-256":  "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
		"sha-384":  "cb00753f45a35e8bb5a03d699ac65007272c32ab0eded1631a8b605a43ff5bed8086072ba1e7cc2358baeca134c825a7",
		"sha-512":  "ddaf35a193617abacc417349ae20413112e6fa4e89a97ea20a9eeee64b55d39a2192992a274fc1a836ba3c23a3feebbd454d4423643ce80e2a9ac94fa54ca49f",
		"sha3-224": "e642824c3f8cf24ad09234ee7d3c766fc9a3a5168d0c94ad73b46fdf",
		"sha3-256": "3a985da74fe225b2045c172d6bd390bd855f086e3e9d525b46bfe24511431532",
		"sha3-384": "ec01498288516fc926459f58e2c6ad8df9b473cb0fc08c2596da7cf0e49be4b298d88cea927ac7f539f1edf228376d25",
		"sha3-512": "b751850b1a57168a5693cd924b6b096e08f621827444f70d884f5d0240d2712e10e116e9192af3c91a7ec57647e3934057340b4cf408d5a56592f8274eec53f0",
		"md5":      "900150983cd24fb0d6963f7d28e17f72",
	} {
		tmpl := fmt.Sprintf(`{{#hash algorithm='%s' encoding='hex'}}abc{{/hash}}`, algorithm)
		if got, err := (&templateRenderer{}).render(tmpl, len(want)); err != nil || got != want {
			t.Errorf("%s: %q %v", algorithm, got, err)
		}
	}
}

func TestHashImportedResponse(t *testing.T) {
	stub := models.RestStub{Name: "digest", Type: "template", Method: "POST", Path: "/hash", ResponseHeaders: `{"X-Digest":"{{#hash encoding='hex' algorithm=request.query.alg.first}}{{{request.body}}}{{/hash}}"}`,
		ResponseBody: `{{#assign 'd'}}{{#hash algorithm='md5' encoding='base64'}}text to hash{{/hash}}{{/assign}}{{{d}}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/projects/1/hash?alg=sha-256", strings.NewReader("привет<&>"))
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Header().Get("X-Digest") != "0e0936052acd43f0517e577e3fa4cecf6fe69386378df07ce7225393c7b1c7df" || w.Body.String() != "J3A5Rbm86ssJVG0uEDrTYA==" {
		t.Fatal(w.Code, w.Header(), w.Body.String())
	}
}

func TestHashOptionsAndLimits(t *testing.T) {
	for _, src := range []string{`{{hash 'abc'}}`, `{{#hash algorithm='md5'}}abc{{/hash}}`, `{{#hash encoding='hex'}}abc{{/hash}}`, `{{#hash algorithm='x' encoding='hex'}}abc{{/hash}}`, `{{#hash algorithm='md2' encoding='binary'}}abc{{/hash}}`} {
		if _, err := compileTemplate(src, false, nil); err == nil {
			t.Errorf("accepted %s", src)
		}
	}
	tmpl := `{{#hash algorithm='sha-256' encoding='hex'}}{{/hash}}`
	if got, err := (&templateRenderer{}).render(tmpl, 64); err != nil || got != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Fatal(got, err)
	}
	if _, err := (&templateRenderer{}).render(tmpl, 63); err == nil {
		t.Error("ignored output limit")
	}
	if _, err := (&templateRenderer{steps: 65536}).render(tmpl, 64); err == nil {
		t.Error("ignored work limit")
	}
}
