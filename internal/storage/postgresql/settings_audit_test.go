package postgresql

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
)

func TestProjectSettingsAudit(t *testing.T) {
	s := auditTestStorage(t, 116)
	ctx := audit.WithActor(context.Background(), "operator")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	chaos := models.DefaultChaosSettings()
	check(s.PutChaosSettings(ctx, 1, chaos))
	check(s.PutChaosSettings(ctx, 1, chaos))
	chaos.Enabled = true
	check(s.PutChaosSettings(ctx, 1, chaos))
	ms := 18
	check(s.PutProjectDelay(ctx, 1, models.DelayDistribution{Type: "fixed", Milliseconds: &ms}))
	check(s.PutProjectDelay(ctx, 1, models.DelayDistribution{Type: "none"}))
	on := true
	_, err := s.UpdateJournalSettings(ctx, 1, models.JournalSettingsUpdate{RecordBodies: &on})
	check(err)
	_, err = s.UpdateJournalSettings(ctx, 1, models.JournalSettingsUpdate{HeaderNames: []string{"x-test"}})
	check(err)
	_, err = s.UpdateJournalSettings(ctx, 1, models.JournalSettingsUpdate{RecordWebhookTraffic: &on})
	check(err)
	_, err = s.UpdateJournalSettings(ctx, 1, models.JournalSettingsUpdate{RecordExpressionOutput: &on})
	check(err)
	_, err = s.UpdateJournalSettings(ctx, 1, models.JournalSettingsUpdate{RecordClientIP: &on})
	check(err)
	_, err = s.UpdateJournalSettings(ctx, 1, models.JournalSettingsUpdate{RecordResponses: &on})
	check(err)
	session, err := s.StartProxyRecording(ctx, 1, "https://example.com", "", "")
	check(err)
	if _, err = s.StartProxyRecording(ctx, 1, "https://example.com", "", ""); err == nil {
		t.Fatal("expected active session conflict")
	}
	check(s.StopProxyRecording(ctx, 1, session.ID))
	rule := models.NamedRateLimit{ID: "slow", RateLimit: models.RateLimit{Rate: 5, Unit: "seconds"}}
	check(s.CreateRateLimit(ctx, 1, rule))
	_, err = s.db.Exec("SELECT take_rest_rate_limit(1,'slow')")
	check(err)
	rule.Burst = 1
	check(s.UpdateRateLimit(ctx, 1, rule))
	check(s.ReplaceRateLimits(ctx, 1, models.RateLimits{Limits: map[string]models.RateLimit{"slow": rule.RateLimit}, Default: "slow"}))
	check(s.DeleteRateLimit(ctx, 1, "slow"))
	events, err := s.ProjectAuditEvents(ctx, 1, 0, 100, true)
	check(err)
	slices.Reverse(events)
	var got []string
	for _, e := range events {
		if e.Actor == nil || *e.Actor != "operator" {
			t.Fatalf("event without operator: %+v", e)
		}
		got = append(got, strings.Join([]string{e.ResourceType, e.ResourceName, e.Action, strings.Join(e.ChangedFields, ",")}, "/"))
	}
	want := []string{
		"setting/Chaos/created/", "setting/Chaos/updated/settings", "setting/Response delay/created/", "setting/Response delay/deleted/",
		"setting/Request journal/created/", "setting/Request journal/updated/header_names", "setting/Request journal/updated/record_webhook_traffic", "setting/Request journal/updated/record_expression_output", "setting/Request journal/updated/record_client_ip", "setting/Request journal/updated/record_responses",
		"setting/Proxy recording/created/", "setting/Proxy recording/deleted/",
		"rate_limit/slow/created/", "rate_limit/slow/updated/burst", "rate_limit/slow/updated/is_default", "rate_limit/slow/deleted/",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("history: %v", got)
	}
	down, err := os.ReadFile("../../../migrations/45_project_settings_audit.down.sql")
	check(err)
	_, err = s.db.Exec(string(down))
	check(err)
	check(s.CreateRateLimit(ctx, 1, rule))
	after, err := s.ProjectAuditEvents(ctx, 1, 0, 100, true)
	if err != nil || len(after) != len(want) {
		t.Fatal(after, err)
	}
}

func TestExpressionOutputMigrationRoundTrip(t *testing.T) {
	s := auditTestStorage(t, 64)
	if _, err := s.db.Exec("INSERT INTO project_journal_capture(project_id,record_webhook_traffic) VALUES(1,true)"); err != nil {
		t.Fatal(err)
	}
	apply := func(direction string) {
		t.Helper()
		script, err := os.ReadFile("../../../migrations/65_expression_diagnostics." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.db.Exec(string(script)); err != nil {
			t.Fatal(err)
		}
	}
	// Read only the columns in schema 65. The current settings reader also
	// requires fields introduced by later migrations.
	checkSettings := func(wantWebhook bool) {
		t.Helper()
		var webhook, expression bool
		err := s.db.QueryRow("SELECT record_webhook_traffic, record_expression_output FROM project_journal_capture WHERE project_id=1").Scan(&webhook, &expression)
		if err != nil || webhook != wantWebhook || expression {
			t.Fatal(webhook, expression, err)
		}
	}
	apply("up")
	checkSettings(true)
	if _, err := s.db.Exec("UPDATE project_journal_capture SET record_expression_output=true WHERE project_id=1"); err != nil {
		t.Fatal(err)
	}
	apply("down")
	if _, err := s.db.Exec("UPDATE project_journal_capture SET record_webhook_traffic=false WHERE project_id=1"); err != nil {
		t.Fatal(err)
	}
	apply("up")
	checkSettings(false)
}
