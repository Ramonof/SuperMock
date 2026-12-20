package postgresql

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestRestoreProjectSettings(t *testing.T) {
	s := auditTestStorage(t, 59)
	ctx := audit.WithActor(context.Background(), "editor")
	if _, err := s.db.Exec(`INSERT INTO projects(name) VALUES('second');
		BEGIN;
		INSERT INTO project_chaos VALUES(1,'{"enabled":true,"percentage":100,"modes":["http_error"],"statuses":[503]}');
		INSERT INTO project_response_delays VALUES(1,'{"type":"fixed","milliseconds":45}');
		INSERT INTO project_journal_capture(project_id,record_bodies,record_url,record_origin,header_names,query_names,cookie_names,include_binary_bodies)
			VALUES(1,true,true,true,'{"X-Trace"}','{source}','{sid}',true);
		COMMIT`); err != nil {
		t.Fatal(err)
	}
	// Restore a journal version saved before webhook, expression, client IP and response capture existed.
	for _, name := range []string{"60_webhook_traffic", "65_expression_diagnostics", "111_journal_client_ip", "116_journal_responses"} {
		migration, err := os.ReadFile("../../../migrations/" + name + ".up.sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.db.Exec(string(migration)); err != nil {
			t.Fatal(err)
		}
	}
	history, err := s.ProjectVersions(ctx, 1, 0, 10)
	if err != nil || len(history) != 1 || history[0].Count != 3 {
		t.Fatal(history, err)
	}
	initial := history[0].ID
	read := func(project int, asset string) any {
		t.Helper()
		var result any
		var err error
		switch asset {
		case "chaos":
			result, err = s.ChaosSettings(ctx, project)
		case "delay":
			result, err = s.ProjectDelay(ctx, project)
		case "journal_settings":
			result, err = s.JournalSettings(ctx, project)
		}
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	head := initial
	for _, asset := range []string{"chaos", "delay", "journal_settings"} {
		t.Run(asset, func(t *testing.T) {
			saved, defaults := read(1, asset), read(2, asset)
			if asset == "journal_settings" && saved.(models.JournalSettings).RecordResponses {
				t.Fatal("older version enabled response capture")
			}
			if reflect.DeepEqual(saved, defaults) {
				t.Fatal("fixture equals default")
			}
			req := models.VersionRestore{Head: head, Asset: asset, Key: "project", Side: "before"}
			removed, err := s.RestoreVersionAsset(ctx, 1, initial, req)
			if err != nil || removed <= head || !reflect.DeepEqual(read(1, asset), defaults) {
				t.Fatal(removed, err, read(1, asset))
			}
			req.Side = "after"
			if _, err := s.RestoreVersionAsset(ctx, 1, initial, req); !errors.Is(err, storage.ErrConflict) {
				t.Fatal("stale restore", err)
			}
			req.Head, req.Side, req.Compare = removed, "before", "latest"
			restored, err := s.RestoreVersionAsset(ctx, 1, initial, req)
			if err != nil || restored <= removed || !reflect.DeepEqual(read(1, asset), saved) || !reflect.DeepEqual(read(2, asset), defaults) {
				t.Fatal(restored, err)
			}
			req.Head, req.Side, req.Compare = restored, "after", ""
			head, err = s.RestoreVersionAsset(ctx, 1, initial, req)
			if err != nil || head != restored {
				t.Fatal("no-op restore", head, err)
			}
			versions, err := s.ProjectVersions(ctx, 1, 0, 1)
			if err != nil || len(versions) != 1 || versions[0].Actor == nil || *versions[0].Actor != "editor" || versions[0].Count != 1 {
				t.Fatal(versions, err)
			}
		})
	}
}
