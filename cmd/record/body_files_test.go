package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const filePlaybackBundle = `mappings:
  - request: {method: GET, url: /file}
    response:
      status: 200
      bodyFileName: nested/example.txt
      transformers: [response-template]
  - request: {method: GET, url: /image}
    response: {status: 200, bodyFileName: image.dat}
  - request: {method: GET, url: /empty}
    response: {status: 200, bodyFileName: empty}
`

func TestPlaybackBodyFilesAndReload(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  orders: {port: -1}\n  billing: {port: -1}\n")
	for _, service := range []string{"orders", "billing"} {
		writePlayback(t, dir, service+"/stub-mappings.yaml", filePlaybackBundle)
		writePlayback(t, dir, service+"/__files/nested/example.txt", service+" {{request.method}}")
		writePlayback(t, dir, service+"/__files/image.dat", "\x00\xfe\xff")
		writePlayback(t, dir, service+"/__files/empty", "")
	}
	urls := startPlayback(t, 3, "--wiremock-dir", dir, "--admin-port=-1")
	check := func(svc, path, want string) {
		t.Helper()
		if got := playbackRequest(t, "GET", urls[svc]+path, "", 200); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	check("orders", "/file", "orders GET")
	check("billing", "/file", "billing GET")
	check("orders", "/image", "\x00\xfe\xff")
	check("orders", "/empty", "")
	playbackRequest(t, "GET", urls["orders"]+"/__files/nested/example.txt", "", 404)
	reload := func(status int, want string) {
		t.Helper()
		out := playbackRequest(t, "POST", urls["Runner admin"]+"/v1/serve/reload", "", status)
		var report struct{ Results []reloadResult }
		if json.Unmarshal([]byte(out), &report) != nil || len(report.Results) != 2 || report.Results[0].Outcome != "unchanged" || report.Results[1].Outcome != want {
			t.Fatal(out)
		}
	}
	writePlayback(t, dir, "orders/__files/unrelated", "ignored")
	reload(200, "unchanged")
	const ref = "orders/__files/nested/example.txt"
	writePlayback(t, dir, ref, "second {{request.method}}")
	check("orders", "/file", "orders GET")
	reload(200, "reloaded")
	check("orders", "/file", "second GET")
	if err := os.Remove(filepath.Join(dir, ref)); err != nil {
		t.Fatal(err)
	}
	reload(500, "failed")
	check("orders", "/file", "second GET")
	writePlayback(t, dir, ref, "third")
	reload(200, "reloaded")
	check("orders", "/file", "third")
	check("billing", "/file", "billing GET")
}

func TestPlaybackBodyFilesWatch(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  orders: {port: -1}\n")
	writePlayback(t, dir, "orders/stub-mappings.yaml", "mappings: [{request: {method: GET, url: /}, response: {status: 200, bodyFileName: body.txt}}]")
	writePlayback(t, dir, "orders/__files/body.txt", "before")
	base := startPlayback(t, 1, "--wiremock-dir", dir, "--watch")["orders"]
	if got := playbackRequest(t, "GET", base+"/", "", 200); got != "before" {
		t.Fatal(got)
	}
	writePlayback(t, dir, "orders/__files/body.txt", "after!")
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		if playbackRequest(t, "GET", base+"/", "", 200) == "after!" {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatal("body-only edit was not applied")
}

func TestPlaybackBodyFileValidation(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "private", "secret")
	writePlayback(t, dir, "__files/ok", "text")
	for _, name := range []string{"", ".", "..", "../private", "/private", "C:/private", "a\\b", "nested/../ok", "./ok", "ok:stream", "{{request.method}}", "missing", "ok/"} {
		input := fmt.Sprintf(`{"mappings":[{"response":{"bodyFileName":%q}}]}`, name)
		if _, _, err := inlineBodyFiles(dir, []byte(input)); err == nil {
			t.Fatal("accepted", name)
		}
	}
	for _, field := range []string{"jsonBody", "body", "base64Body"} {
		input := fmt.Sprintf(`{"mappings":[{"response":{"bodyFileName":"ok",%q:"x"}}]}`, field)
		if _, _, err := inlineBodyFiles(dir, []byte(input)); err == nil {
			t.Fatal(field)
		}
	}
	if _, err := readResponseFile(dir, "ok", 3); err == nil {
		t.Fatal("ignored size limit")
	}
	input := []byte(`{"mappings":[{"response":{"bodyFileName":"ok","transformerParameters":{"large":9007199254740993}}},{"response":{"bodyFileName":"ok"}}]}`)
	got, hashes, err := inlineBodyFiles(dir, input)
	if err != nil || len(hashes) != 1 || !bytes.Contains(got, []byte("9007199254740993")) || strings.Count(string(got), `"body":"text"`) != 2 {
		t.Fatal(string(got), err)
	}
}

func TestPlaybackBodyFileRejectsLinks(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "__files/ok", "text")
	writePlayback(t, dir, "outside/secret", "private")
	for _, name := range []string{"file", "parent"} {
		target := filepath.Join(dir, "outside")
		ref := name
		if name == "file" {
			target = filepath.Join(target, "secret")
		} else {
			ref += "/secret"
		}
		if err := os.Symlink(target, filepath.Join(dir, "__files", name)); err != nil {
			t.Skip(err)
		}
		if _, err := readResponseFile(dir, ref, 100); err == nil {
			t.Fatal("followed link", name)
		}
	}
}

const recordingPreview = `{"mappings":[
  {"request":{"method":"GET","url":"/literal"},"response":{"status":200,"bodyFileName":"recorded-01020304-1234-4aac-8888-000000000000.txt","transformerParameters":{"supermockBodyFiles":{"recorded-01020304-1234-4aac-8888-000000000000.txt":"e3tyZXF1ZXN0Lm1ldGhvZH19"}}}},
  {"request":{"method":"GET","url":"/bin"},"response":{"status":200,"bodyFileName":"recorded-01020304-1234-4aac-8888-000000000001.bin","transformerParameters":{"supermockBodyFiles":{"recorded-01020304-1234-4aac-8888-000000000001.bin":"AP7/"}}}}
]}`

func TestPlaybackRecordingPreview(t *testing.T)         { checkRecordingPreview(t, false) }
func TestRunnerExtensionsRecordingPreview(t *testing.T) { checkRecordingPreview(t, true) }

func checkRecordingPreview(t *testing.T, java bool) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	writePlayback(t, dir, "shop/stub-mappings.yaml", recordingPreview)
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	writePlayback(t, dir, "shop/__files/recorded-01020304-1234-4aac-8888-000000000000.txt", "local file")
	var base string
	if java {
		_, routes := startExtensionFixture(t, dir, "--use-chunked-encoding", "body_file")
		base = routes["Serving shop"]
	} else {
		base = startPlayback(t, 3, "--wiremock-dir", dir, "--admin-port=-1", "--use-chunked-encoding", "body_file")["shop"]
	}
	for path, want := range map[string]string{"/literal": "{{request.method}}", "/bin": "\x00\xfe\xff"} {
		if got := playbackRequest(t, "GET", base+path, "", 200); got != want {
			t.Errorf("%s: %q", path, got)
		}
	}
}

func TestRecordingPreviewFiles(t *testing.T) {
	dir := t.TempDir()
	const name = "recorded-01020304-1234-4aac-8888-000000000000.txt"
	writePlayback(t, dir, "__files/"+name, "fallback")
	data, hashes, err := inlineBodyFiles(dir, []byte(recordingPreview))
	if err != nil || len(hashes) != 0 || !bytes.Contains(data, []byte(`"body":"{{request.method}}"`)) || !bytes.Contains(data, []byte(`"base64Body":"AP7/"`)) || bytes.Contains(data, []byte("bodyFileName")) || bytes.Contains(data, []byte("transformerParameters")) {
		t.Fatal(string(data), hashes, err)
	}
	for _, bad := range []string{
		strings.Replace(recordingPreview, name, "recorded-01020304-1234-4aac-8888-000000000009.txt", 1),
		strings.Replace(recordingPreview, `"e3tyZXF1ZXN0Lm1ldGhvZH19"`, `null`, 1),
		strings.Replace(recordingPreview, `"supermockBodyFiles":{`, `"supermockBodyFiles":{"other":"YQ==",`, 1),
	} {
		if _, _, err := inlineBodyFiles(dir, []byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
}
