package postgresql

import (
	"context"
	"testing"
)

func TestUserTeamsOnlyListsMemberships(t *testing.T) {
	s := auditTestStorage(t, 79)
	_, err := s.db.Exec(`INSERT INTO users(username,password_hash,role) VALUES ('owner','','admin'),('reader','','user');
		INSERT INTO teams(name) VALUES('QA_1'),('QaB'),('private');
		INSERT INTO team_members(team_id,user_id) VALUES(1,2),(2,2),(3,1)`)
	if err != nil {
		t.Fatal(err)
	}
	for filter, want := range map[string]int{"": 2, "Qa": 2, "_": 1, "%": 0, "private": 0} {
		teams, err := s.UserTeams(context.Background(), 2, filter)
		if err != nil || teams == nil || len(teams) != want {
			t.Errorf("filter %q: %v, %v", filter, teams, err)
		}
	}
}
