package main

import "testing"

func TestPlaybackJavaWhitespace(t *testing.T)         { checkPlaybackWhitespace(t, false) }
func TestRunnerExtensionsJavaWhitespace(t *testing.T) { checkPlaybackWhitespace(t, true) }

func checkPlaybackWhitespace(t *testing.T, java bool) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", `services:
  shop: {port: -1}
  other: {port: -1}
`)
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	writePlayback(t, dir, "shop/stub-mappings.yaml", `mappings:
  - request:
      method: POST
      urlPath: /lines
      bodyPatterns:
        - matches: 'a\h+b\Rc'
    response: {body: matched}
`)
	var base string
	if java {
		_, routes := startExtensionFixture(t, dir)
		base = routes["Serving shop"]
	} else {
		base = startPlayback(t, 2, "--wiremock-dir", dir)["shop"]
	}
	for _, body := range []string{"a\tb\r\nc", "a\u180eb\u2029c", "a \u00a0b\u0085c"} {
		if got := playbackRequest(t, "POST", base+"/lines", body, 200); got != "matched" {
			t.Fatal(got)
		}
	}
	for _, body := range []string{"a\nb\nc", "a b\n\nc", "a\u200bb\nc"} {
		playbackRequest(t, "POST", base+"/lines", body, 404)
	}
}
