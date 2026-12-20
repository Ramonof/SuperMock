package main

import (
	"strings"
	"testing"
)

func TestRunnerExtensionsFileTemplates(t *testing.T) {
	dir := setupFileTemplates(t)
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	_, urls := startExtensionFixture(t, dir, "--use-chunked-encoding", "body_file")
	base, admin := urls["Serving shop"], urls["Serving Runner admin"]
	checkFileTemplates(t, dir, base, admin)
	// A failed reload must not replace the file data of the active mappings.
	writePlayback(t, dir, "shop/__files/pages/en.txt", "{{#if}}")
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 500)
	if got := playbackRequest(t, "GET", base+"/page/en?name=Jo", "", 200); got != "Updated Jo" {
		t.Fatal(got)
	}
	writePlayback(t, dir, "shop/__files/pages/en.txt", "replacement")
	writePlayback(t, dir, "shop/stub-mappings.yaml", strings.Replace(fileTemplateBundle, "status: 200", "status: 200, invalid", 1))
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 500)
	if got := playbackRequest(t, "GET", base+"/page/en?name=Jo", "", 200); got != "Updated Jo" {
		t.Fatal(got)
	}
	writePlayback(t, dir, "shop/stub-mappings.yaml", "mappings: []")
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 200)
	playbackRequest(t, "GET", base+"/page/en", "", 404)
}

func TestRunnerExtensionsFilteredFileTemplate(t *testing.T) {
	dir := setupFileTemplates(t)
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	writePlayback(t, dir, "shop/stub-mappings.yaml", `mappings:
  - id: 2db46023-1212-4997-a903-18483f7bdcee
    request: {method: GET, url: /filtered}
    response:
      status: 200
      bodyFileName: "stock/{{request.headers.X-Product}}.txt"
      transformers: [response-template]
`)
	writePlayback(t, dir, "shop/__files/stock/box.txt", "product={{request.headers.X-Product}}")
	_, urls := startExtensionFixture(t, dir)
	base := urls["Serving shop"]
	if got := playbackRequest(t, "GET", base+"/filtered", "", 200); got != "product=box" {
		t.Fatal(got)
	}
	writePlayback(t, dir, "shop/__files/stock/box.txt", "reloaded={{request.headers.X-Product}}")
	playbackRequest(t, "POST", urls["Serving Runner admin"]+"/v1/serve/reload", "", 200)
	if got := playbackRequest(t, "GET", base+"/filtered", "", 200); got != "reloaded=box" {
		t.Fatal(got)
	}
}

func TestRunnerExtensionsNestedFileTemplates(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	writePlayback(t, dir, "shop/stub-mappings.yaml", nestedResponseFiles)
	writePlayback(t, dir, "shop/__files/locales/fr/page-start-v2.txt", "Démarrer {{request.method}}")
	writePlayback(t, dir, "shop/__files/locales/fr/index.txt", "Accueil")
	_, urls := startExtensionFixture(t, dir)
	base := urls["Serving shop"]
	if got := playbackRequest(t, "GET", base+"/docs/fr/start?version=2", "", 200); got != "Démarrer GET" {
		t.Fatal(got)
	}
	writePlayback(t, dir, "shop/__files/locales/de/index.txt", "Inhalt")
	playbackRequest(t, "POST", urls["Serving Runner admin"]+"/v1/serve/reload", "", 200)
	if got := playbackRequest(t, "GET", base+"/index?language=de", "", 200); got != "Inhalt" {
		t.Fatal(got)
	}
}

func TestRunnerExtensionsPublishedFileTemplate(t *testing.T) {
	source := t.TempDir()
	selectedFileProject(t, source)
	bundle, err := readPublishedBundle(source, false)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	writePlayback(t, dir, "shop/stub-mappings.yaml", string(bundle))
	_, urls := startExtensionFixture(t, dir)
	base := urls["Serving shop"]
	if got := playbackRequest(t, "GET", base+"/page?lang=en&name=Lee", "", 200); got != "Welcome Lee" {
		t.Fatal(got)
	}
	if got := playbackRequest(t, "GET", base+"/raw", "", 200); got != "\x00\xff{{request.method}}" {
		t.Fatal(got)
	}
}
