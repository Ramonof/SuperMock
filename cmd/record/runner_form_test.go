package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func extensionPost(t *testing.T, target, media, body string, status int) string {
	t.Helper()
	resp, err := http.Post(target, media, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status {
		t.Fatalf("%s: want %d got %d, %.200s (%v)", target, status, resp.StatusCode, data, err)
	}
	return string(data)
}

func TestRunnerExtensionsFormParameters(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  orders: {port: -1}\n  billing: {port: -1}\n")
	const bundle = `mappings:
  - request:
      method: POST
      urlPath: /form
      formParameters:
        tool: {equalTo: "A+B & C"}
        tag: {hasExactly: [{equalTo: alpha}, {equalTo: beta}]}
        title: {equalTo: "café"}
        empty: {equalTo: ""}
    response:
      status: 201
      body: 'ok:{{request.query.title}}'
      transformers: [response-template, fixture-transform]
  - request: {method: POST, urlPath: /form}
    priority: 10
    response: {status: 422}
`
	for _, name := range []string{"orders", "billing"} {
		writePlayback(t, dir, name+"/stub-mappings.yaml", bundle)
	}
	_, routes := startExtensionFixture(t, dir)
	url := routes["Serving orders"] + "/form?title=query&tag=beta"
	const media = "application/x-www-form-urlencoded"
	const data = "t%6Fol=A%2BB+%26+C&tag=alpha&empty=&tag=beta&title=caf%C3%A9"
	for _, tc := range []struct {
		media, body string
		status      int
	}{
		{media, data, 201},
		{media + "; charset=ISO-8859-1", strings.Replace(data, "%C3%A9", "%E9", 1), 201},
		{media, strings.Replace(data, "&tag=beta", "", 1), 422},
		{"text/plain", data, 422},
		{media, "tool=%ZZ", 400},
		{media, strings.Repeat("x=1&", 10001), 400},
		{media, data, 201},
	} {
		if got := extensionPost(t, url, tc.media, tc.body, tc.status); tc.status == 201 && got != "changed:ok:query" {
			t.Fatal(got)
		}
	}
}
