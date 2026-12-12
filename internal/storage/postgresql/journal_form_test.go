package postgresql

import (
	"context"
	"encoding/json"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestJournalFormParametersRequireRecordedFormAndBody(t *testing.T) {
	s := Storage{db: journalTestDB(t)}
	ctx := context.Background()
	form := "sku=first&sku=A%2BB+C&note="
	formType := "application/x-www-form-urlencoded; charset=UTF-8"
	for _, tc := range []struct {
		project           int
		body, contentType string
	}{
		{1, form, formType}, {2, form, formType}, {1, form, ""},
		{1, form, "text/plain"}, {1, form + "&bad=%", formType},
		{1, "sku=A%2BB+C", formType}, {1, "", formType},
		{1, form + "&draft=yes", formType},
	} {
		entry := models.RestRequestLog{ProjectID: tc.project, Method: "POST", Path: "/submit", Status: 201}
		if tc.body != "" {
			entry.RequestBody = &tc.body
		}
		if tc.contentType != "" {
			entry.RequestFields = &models.JournalFields{Headers: map[string][]string{"Content-Type": {tc.contentType}}}
		}
		if err := s.RecordRestRequest(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}
	var rules models.RequestConditions
	if err := json.Unmarshal([]byte(`{"formParameters":{"sku":{"equalTo":"A+B C"},"note":{"equalTo":""},"draft":{"absent":true}}}`), &rules); err != nil {
		t.Fatal(err)
	}
	filter := models.RequestLogFilter{Rules: &rules}
	rows, err := s.FindRestRequests(ctx, "1", filter, 1)
	if err != nil || len(rows) != 1 || rows[0].ID != 1 {
		t.Fatal(rows, err)
	}
	if n, err := s.DeleteFilteredRestRequests(ctx, "1", filter); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if n, err := s.CountRestRequests(ctx, "2", filter); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
