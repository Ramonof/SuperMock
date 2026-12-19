package postgresql

import (
	"context"
	"testing"
)

func TestUserDirectoryPage(t *testing.T) {
	s := auditTestStorage(t, 79)
	_, err := s.db.Exec(`INSERT INTO users(username,password_hash,role) VALUES
		('bob','','user'), ('qa_Alice','private','admin'), ('QA_%','','user'), ('QAxy','','user')`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		filter string
		offset int
		total  int
		name   string
	}{
		{"QA_", 0, 2, "qa_Alice"},
		{"qa_", 1, 2, "QA_%"},
		{"%", 0, 1, "QA_%"},
		{"qa_", 2, 2, ""},
		{"unknown", 0, 0, ""},
	} {
		page, total, err := s.UserPage(context.Background(), tc.filter, 1, tc.offset)
		if err != nil || total != tc.total || page == nil || len(page) > 1 ||
			(len(page) == 0) != (tc.name == "") || len(page) == 1 && (page[0].Username != tc.name || page[0].PasswordHash != "") {
			t.Fatalf("query %q at %d returned %d rows, total %d, err %v", tc.filter, tc.offset, len(page), total, err)
		}
	}
}
