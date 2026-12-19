package postgresql

import (
	"context"
	"errors"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestUserProjectSearch(t *testing.T) {
	s := auditTestStorage(t, 79)
	_, err := s.db.Exec(`INSERT INTO users(username,password_hash,role) VALUES ('root','','admin'),('alice','','user'),('bob','','user');
		INSERT INTO projects(name) VALUES('API_b'),('api_A'),('apiZ'),('hidden');
		INSERT INTO role_models(project_id,user_id,role) VALUES(2,2,'read'),(3,2,'write'),(5,3,'admin');
		INSERT INTO teams(name) VALUES('QA'),('staff');
		INSERT INTO team_members(team_id,user_id) VALUES(1,2),(2,3);
		INSERT INTO project_team_roles(project_id,team_id,role) VALUES(2,1,'write'),(3,1,'read'),(5,2,'admin');
		INSERT INTO project_workspace_roles(project_id,role) VALUES(4,'read');`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		user, offset int
		name, sort   string
		kind         string
		id           int
		total, first int
		role         string
	}{
		{2, 0, "API_", "name,-createdDate", "", 0, 2, 3, "write"},
		{2, 1, "API_", "name", "team", 1, 2, 2, "write"},
		{2, 0, "", "-name", "user", 2, 2, 2, "write"},
		{2, 0, "", "", "team", 2, 0, 0, ""},
		{2, 0, "", "", "user", 3, 0, 0, ""},
		{2, 9, "", "", "", 0, 3, 0, ""},
		{2, 0, "z", "", "", 0, 1, 4, "read"},
		{1, 0, "hidden", "", "", 0, 1, 5, "admin"},
		{1, 0, "", "name", "team", 2, 1, 5, "admin"},
	} {
		filter := models.UserProjectFilter{Name: tc.name, Sort: tc.sort, SubjectType: tc.kind, SubjectID: tc.id, Offset: tc.offset, Limit: 1}
		list, total, err := s.UserProjects(context.Background(), tc.user, filter)
		if err != nil || total != tc.total || list == nil || len(list) > 1 || (len(list) == 0) != (tc.first == 0) ||
			len(list) == 1 && (list[0].ID != tc.first || list[0].Role != tc.role || list[0].CreatedDate.IsZero()) {
			t.Errorf("%+v: got %+v total %d, err %v", tc, list, total, err)
		}
	}
}

func TestProjectSortFields(t *testing.T) {
	for _, bad := range []string{"name,", "name,-name", "id", "name desc", "-createdDate,name,createdDate"} {
		if _, err := projectOrdering(bad); !errors.Is(err, storage.ErrProjectSort) {
			t.Errorf("accepted %q", bad)
		}
	}
	if order, err := projectOrdering(""); err != nil || order != "p.created_at DESC,p.id" {
		t.Fatal(order, err)
	}
}
