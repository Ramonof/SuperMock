package postgresql

import (
	"context"
	"encoding/json"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestJournalFieldSettingsAndSearch(t *testing.T) {
	ctx := context.Background()
	s := Storage{db: journalTestDB(t)}
	_, err := s.db.Exec(`CREATE TEMP TABLE project_journal_capture(project_id int PRIMARY KEY,record_bodies boolean NOT NULL,header_names text[] NOT NULL,query_names text[] NOT NULL,cookie_names text[] NOT NULL,record_url boolean NOT NULL,record_origin boolean NOT NULL, include_binary_bodies boolean NOT NULL,record_webhook_traffic boolean NOT NULL, record_expression_output boolean NOT NULL,record_client_ip boolean NOT NULL,record_responses boolean NOT NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := s.JournalSettings(ctx, 1)
	if err != nil || cfg.RecordResponses || cfg.RecordClientIP || cfg.RecordExpressionOutput || cfg.RecordBodies || cfg.RecordWebhookTraffic || len(cfg.HeaderNames) > 0 {
		t.Fatal(cfg, err)
	}
	on := true
	if _, err := s.UpdateJournalSettings(ctx, 1, models.JournalSettingsUpdate{RecordResponses: &on, RecordClientIP: &on, RecordExpressionOutput: &on, RecordWebhookTraffic: &on, RecordBodies: &on, HeaderNames: []string{"x-tag"}}); err != nil {
		t.Fatal(err)
	}
	cfg, err = s.UpdateJournalSettings(ctx, 1, models.JournalSettingsUpdate{QueryNames: []string{"q"}})
	if err != nil || !cfg.RecordResponses || !cfg.RecordClientIP || !cfg.RecordExpressionOutput || !cfg.RecordWebhookTraffic || !cfg.RecordBodies || len(cfg.QueryNames) != 1 || len(cfg.HeaderNames) != 1 || cfg.HeaderNames[0] != "X-Tag" {
		t.Fatal(cfg, err)
	}
	cfg, err = s.UpdateJournalSettings(ctx, 1, models.JournalSettingsUpdate{HeaderNames: []string{}})
	if err != nil || !cfg.RecordBodies || len(cfg.HeaderNames) != 0 || len(cfg.QueryNames) != 1 {
		t.Fatal(cfg, err)
	}
	entry := models.RestRequestLog{Method: "POST", Path: "/post", Status: 200, ProjectID: 1}
	if err := s.RecordRestRequest(ctx, entry); err != nil {
		t.Fatal(err)
	}
	body := "tea"
	entry.RequestFields = &models.JournalFields{Headers: map[string][]string{"X-Tag": {"one", "two"}}, Query: map[string][]string{"q": {}}}
	for _, project := range []int{1, 2, 1} {
		entry.ProjectID = project
		if err := s.RecordRestRequest(ctx, entry); err != nil {
			t.Fatal(err)
		}
		entry.RequestBody = &body
	}
	var rules models.RequestConditions
	if err := json.Unmarshal([]byte(`{"headers":{"x-tag":{"equalTo":"two"}},"queryParameters":{"q":{"absent":true}}}`), &rules); err != nil {
		t.Fatal(err)
	}
	f := models.RequestLogFilter{Rules: &rules}
	rows, err := s.FindRestRequests(ctx, "1", f, 10)
	if err != nil || len(rows) != 2 || !rows[0].HasRequestFields || rows[0].RequestFields != nil {
		t.Fatal(rows, err)
	}
	detail, err := s.GetRestRequest(ctx, 1, rows[0].ID)
	if err != nil || detail == nil || detail.RequestFields == nil || !detail.RequestFields.Matches(&rules) {
		t.Fatal(detail, err)
	}
	if n, err := s.CountRestRequests(ctx, "1", models.RequestLogFilter{Search: "TWO"}); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if err := json.Unmarshal([]byte(`[{"equalTo":"tea"}]`), &rules.BodyPatterns); err != nil {
		t.Fatal(err)
	}
	if n, err := s.DeleteFilteredRestRequests(ctx, "1", f); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if n, err := s.CountRestRequests(ctx, "2", f); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestPathTemplateFindCountAndDelete(t *testing.T) {
	ctx := context.Background()
	s := Storage{db: journalTestDB(t)}
	for _, entry := range []struct {
		project int
		target  string
	}{
		{1, "/orders/42?tag=1"}, {1, "/orders/4%32"}, {2, "/orders/42"}, {1, "/orders/43"}, {1, ""},
	} {
		log := models.RestRequestLog{ProjectID: entry.project, Method: "GET", Path: "/orders/42", Status: 200}
		if entry.target != "" {
			log.RequestFields = &models.JournalFields{URL: entry.target}
		}
		if err := s.RecordRestRequest(ctx, log); err != nil {
			t.Fatal(err)
		}
	}
	value := "42"
	u, err := models.NewPathTemplateURL("/orders/{id}", map[string]models.StringMatcher{"id": {EqualTo: &value}})
	if err != nil {
		t.Fatal(err)
	}
	filter := models.RequestLogFilter{Rules: &models.RequestConditions{URL: u}}
	if rows, err := s.FindRestRequests(ctx, "1", filter, 1); err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	if count, err := s.CountRestRequests(ctx, "1", filter); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	if count, err := s.DeleteFilteredRestRequests(ctx, "1", filter); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	if count, err := s.CountRestRequests(ctx, "1", models.RequestLogFilter{}); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	if count, err := s.CountRestRequests(ctx, "2", filter); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestRecordedBasicAuthFindCountAndRemove(t *testing.T) {
	ctx := context.Background()
	s := Storage{db: journalTestDB(t)}
	rules := &models.RequestConditions{BasicAuthCredentials: &models.BasicAuthCredentials{Username: "a", Password: "b"}}
	filter := models.RequestLogFilter{Rules: rules}
	for _, tc := range []struct {
		project int
		auth    []string
	}{
		{1, []string{"basic YTpi"}}, {2, []string{"Basic YTpi"}}, {1, nil}, {1, []string{}}, {1, []string{"Basic YTpj"}}, {1, []string{"Basic YTpi", "Basic YTpi"}},
	} {
		log := models.RestRequestLog{ProjectID: tc.project, Method: "GET", Path: "/test", Status: 200}
		if tc.auth != nil {
			log.RequestFields = &models.JournalFields{Headers: map[string][]string{"Authorization": tc.auth}}
		}
		if err := s.RecordRestRequest(ctx, log); err != nil {
			t.Fatal(err)
		}
	}
	if rows, err := s.FindRestRequests(ctx, "1", filter, 100); err != nil || len(rows) != 1 || rows[0].RequestFields != nil {
		t.Fatal("unexpected search result", err)
	}
	if n, err := s.CountRestRequests(ctx, "1", filter); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if n, err := s.DeleteFilteredRestRequests(ctx, "1", filter); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if n, err := s.CountRestRequests(ctx, "1", models.RequestLogFilter{}); err != nil || n != 4 {
		t.Fatal(n, err)
	}
	if n, err := s.CountRestRequests(ctx, "2", filter); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestJournalClientIPFindCountAndRemoval(t *testing.T) {
	ctx := context.Background()
	s, _, _ := seedWireJournal(t)
	// The seed includes HTTP rows both without fields and with unrelated fields.
	if _, err := s.db.Exec(`INSERT INTO rest_request_logs(project_id,method,path,status,matched,request_fields) VALUES
	(1,'GET','/peer',200,true,'{"clientIp":"2001:db8::1"}'),
	(2,'GET','/foreign',200,true,'{"clientIp":"2001:db8::1"}'),
	(1,'GET','/v4',200,true,'{"clientIp":"192.0.2.9"}')`); err != nil {
		t.Fatal(err)
	}
	var rules models.RequestConditions
	if err := json.Unmarshal([]byte(`{"clientIp":{"not":{"equalTo":"192.0.2.9"}}}`), &rules); err != nil {
		t.Fatal(err)
	}
	f := models.RequestLogFilter{Rules: &rules}
	if rows, err := s.FindRestRequests(ctx, "1", f, 1); err != nil || len(rows) != 1 || rows[0].Path != "/peer" || rows[0].RequestFields != nil {
		t.Fatal(rows, err)
	}
	if n, err := s.CountRestRequests(ctx, "1", f); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	seen := 0
	visit := func(row models.WireJournalEntry) error {
		seen++
		if row.Path != "/peer" || row.RequestFields == nil || row.RequestFields.ClientIP != "2001:db8::1" {
			t.Fatal(row)
		}
		return nil
	}
	if err := s.FindWireRequests(ctx, "1", f, visit); err != nil || seen != 1 {
		t.Fatal(seen, err)
	}
	if err := s.RemoveWireRequests(ctx, "1", f, visit); err != nil || seen != 2 {
		t.Fatal(seen, err)
	}
	if n, err := s.CountRestRequests(ctx, "1", models.RequestLogFilter{}); err != nil || n != 4 {
		t.Fatal(n, err)
	}
	if n, err := s.DeleteFilteredRestRequests(ctx, "2", f); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if n, err := s.CountRestRequests(ctx, "2", models.RequestLogFilter{}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
