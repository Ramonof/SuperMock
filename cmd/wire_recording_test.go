package app

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"SuperStub/internal/storage/postgresql"
)

func checkRecordingStatus(t *testing.T, store *postgresql.Storage, call mappingCall, owner, reader string, project int) {
	t.Helper()
	ctx := context.Background()
	path := "/api/v1/mock-apis/" + strconv.Itoa(project) + "/recordings/status"
	call("GET", path, "", "", 401)
	call("GET", path+"?target=true", reader, "", 400)
	call("GET", "/api/v1/mock-apis/2147483647/recordings/status", owner, "", 404)
	call("GET", "/api/v1/mock-apis/2147483647/recordings/status", reader, "", 403)
	check := func(want string) {
		t.Helper()
		for _, token := range []string{owner, reader} {
			if got := call("GET", path, token, "", 200); strings.TrimSpace(got) != `{"status":"`+want+`"}` {
				t.Fatal(got)
			}
		}
	}
	check("NeverStarted")
	first, err := store.StartProxyRecording(ctx, project, "https://private.invalid/secret", "", "")
	if err != nil {
		t.Fatal(err)
	}
	check("Recording")
	if err = store.StopProxyRecording(ctx, project, first.ID); err != nil {
		t.Fatal(err)
	}
	check("Stopped")
	second, err := store.StartProxyRecording(ctx, project, "https://other.invalid", "", "")
	if err != nil {
		t.Fatal(err)
	}
	check("Recording")
	if err = store.StopProxyRecording(ctx, project, second.ID); err != nil {
		t.Fatal(err)
	}
	check("Stopped")
}
