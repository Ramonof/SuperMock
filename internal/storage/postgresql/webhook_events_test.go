package postgresql

import (
	"SuperStub/internal/domain/models"
	"context"
	"testing"
)

func TestWebhookEventsStayWithOriginatingRequest(t *testing.T) {
	store := Storage{db: journalTestDB(t)}
	ctx := context.Background()
	trace := "f3ce7840-50b6-48d4-ba16-1533aa79cda2"
	entry := models.RestRequestLog{ProjectID: 7, Method: "GET", Path: "/notify", Status: 200, WebhookTrace: &trace, WebhookEvents: models.WebhookEvents{{Result: "scheduled"}, {Result: "scheduled"}}}
	for range 2 {
		if err := store.RecordRestRequest(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}
	update := func(project, index, status int) {
		t.Helper()
		if err := store.UpdateWebhookEvent(ctx, project, trace, index, models.WebhookEvent{Result: "response received", Status: status}); err != nil {
			t.Fatal(err)
		}
	}
	update(7, 1, 204)
	update(7, 0, 503)
	update(8, 0, 401)
	update(7, 2, 404)
	logs, err := store.FindRestRequests(ctx, "7", models.RequestLogFilter{}, 10)
	if err != nil || len(logs) != 1 || len(logs[0].WebhookEvents) != 2 {
		t.Fatal(logs, err)
	}
	before, err := store.GetRestRequest(ctx, 7, logs[0].ID)
	if err != nil || before.WebhookMessages != nil {
		t.Fatal(before, err)
	}
	text := "delivered"
	message := &models.WebhookExchange{Request: models.WebhookMessage{Body: &text}}
	if err := store.UpdateWebhookEvent(ctx, 7, trace, 1, models.WebhookEvent{Status: 204, Result: "response received", Messages: message}); err != nil {
		t.Fatal(err)
	}
	logs, err = store.FindRestRequests(ctx, "7", models.RequestLogFilter{}, 10)
	if err != nil || len(logs) != 1 || logs[0].WebhookMessages != nil || !logs[0].WebhookEvents[1].HasMessages {
		t.Fatal(logs, err)
	}
	detail, err := store.GetRestRequest(ctx, 7, logs[0].ID)
	if err != nil || detail.WebhookEvents[0].Status != 503 || detail.WebhookEvents[1].Status != 204 {
		t.Fatal(detail, err)
	}
	if len(detail.WebhookMessages) != 1 || detail.WebhookMessages["1"].Request.Body == nil || *detail.WebhookMessages["1"].Request.Body != "delivered" {
		t.Fatal(detail)
	}
	if ok, err := store.DeleteRestRequest(ctx, 7, detail.ID); !ok || err != nil {
		t.Fatal(ok, err)
	}
	update(7, 0, 200)
	if n, err := store.CountRestRequests(ctx, "7", models.RequestLogFilter{}); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
