package models

import "time"

// WorkspaceUsage combines activity for the current UTC month with a
// point-in-time inventory. A nil seat limit means the installation has no cap.
type WorkspaceUsage struct {
	ID                      string    `json:"id"`
	CurrentPeriodStart      time.Time `json:"currentPeriodStart"`
	CurrentPeriodEnd        time.Time `json:"currentPeriodEnd"`
	StubCalledCount         int64     `json:"stubCalledCount"`
	ExportCalledCount       int64     `json:"exportCalledCount"`
	OrganisationMemberCount int64     `json:"organisationMemberCount"`
	InvitationCount         int64     `json:"invitationCount"`
	SeatLimit               *int64    `json:"seatLimit"`
	TotalMockAPICount       int64     `json:"totalMockApiCount"`
	TotalDataSourceCount    int64     `json:"totalDataSourceCount"`
	OwnMockAPICount         int64     `json:"ownMockApiCount"`
	TeamMockAPICount        int64     `json:"teamMockApiCount"`
	CollaboratorCount       int64     `json:"collaboratorCount"`
	TotalSeatCount          int64     `json:"totalSeatCount"`
	TeamMemberCount         int64     `json:"teamMemberCount"`
	TotalTeamCount          int64     `json:"totalTeamCount"`
}
