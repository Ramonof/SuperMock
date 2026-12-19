package models

import "time"

type Invitation struct {
	InvitationAccess
	ID        string    `db:"id" json:"id"`
	SenderID  int       `db:"sender_id" json:"senderId,string"`
	Recipient string    `db:"recipient" json:"recipientEmailAddress"`
	Role      string    `db:"role" json:"role"`
	Created   time.Time `db:"created" json:"created"`
	ExpiresAt time.Time `db:"expires_at" json:"expiresAt"`
	NewUser   bool      `db:"new_user" json:"newUser"`
}

type InvitationAccess struct {
	TeamID      int    `db:"team_id" json:"teamId,omitempty"`
	TeamRole    string `db:"team_role" json:"teamRole,omitempty"`
	ProjectID   int    `db:"project_id" json:"projectId,omitempty"`
	ProjectRole string `db:"project_role" json:"projectRole,omitempty"`
}

func (a InvitationAccess) Valid() bool {
	team := a.TeamID == 0 && a.TeamRole == "" || a.TeamID > 0 && a.TeamID <= 2147483647 && (a.TeamRole == "member" || a.TeamRole == "admin")
	project := a.ProjectID == 0 && a.ProjectRole == "" || a.ProjectID > 0 && a.ProjectID <= 2147483647 && (a.ProjectRole == "read" || a.ProjectRole == "write" || a.ProjectRole == "admin")
	return team && project
}
