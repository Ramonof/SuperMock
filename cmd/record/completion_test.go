package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCLICompletion(t *testing.T) {
	t.Setenv("WMC_API_ENDPOINT", "bad-value")
	t.Setenv("WMC_API_TOKEN", "private-token")
	t.Setenv("WMC_DEFAULT_MODE", "invalid")
	for _, tc := range []struct{ shell, registration string }{{"bash", "complete -o default -F _supermock"}, {"zsh", "compdef _supermock"}, {"fish", "complete -c supermock"}} {
		var out, diag bytes.Buffer
		err := runCommand([]string{"completion", "init", "--shell", tc.shell}, &out, &diag)
		if err != nil || diag.Len() != 0 || !strings.Contains(out.String(), tc.registration) || strings.Contains(out.String(), "private-token") {
			t.Fatal(tc.shell, err, diag.String())
		}
		for _, word := range []string{"mock-apis:pull", "config:set", "api_token", "--no-browser", "--wiremock-dir", "--request-log-level", "--shell", "--version", "--help"} {
			if !strings.Contains(out.String(), word) {
				t.Fatal(tc.shell, word)
			}
		}
		var interactive bytes.Buffer
		if err := completionCommand([]string{"init"}, strings.NewReader(tc.shell+"\n"), &interactive, &diag); err != nil || !strings.Contains(diag.String(), "source") || interactive.String() != out.String() {
			t.Fatal(tc.shell, err, diag.String())
		}
	}
}

func TestCLICompletionScopedOptions(t *testing.T) {
	for _, tc := range []struct{ path, want, exclude string }{
		{"run", "--use-chunked-encoding", "--wiremock-jar"},
		{"serve", "--disable-gzip", "--include-services"},
		{"open-api push", "--watch", "--overwrite"},
		{"open-api pull", "--overwrite", "--watch"},
		{"config get", "api_endpoint", "--api"},
		{"login", "--user", "--shell"},
		{"completion init", "--shell", "--user"},
	} {
		words, err := completionOptions(tc.path)
		if err != nil || !strings.Contains(words, tc.want) || strings.Contains(words, tc.exclude) {
			t.Fatal(tc.path, words, err)
		}
	}
	for _, args := range [][]string{nil, {"init", "--shell", "other"}, {"init", "fish"}, {"init", "--shell", "$(echo bad)"}} {
		var out, diag bytes.Buffer
		if err := completionCommand(args, strings.NewReader(""), &out, &diag); err == nil || out.Len() != 0 {
			t.Fatal(args)
		}
	}
}
