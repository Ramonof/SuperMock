package models

type TeamSummary struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type Team struct {
	ID             int    `json:"id"`
	Name           string `json:"name"`
	Members        []int  `json:"members"`
	Administrators []int  `json:"administrators"`
	CanManage      bool   `json:"canManage"`
}

type DirectoryUser struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
}

type TeamDirectory struct {
	Teams []Team          `json:"teams"`
	Users []DirectoryUser `json:"users"`
}

type TeamRosterEntry struct {
	ID         int    `json:"id,string"`
	Username   string `json:"username"`
	Permission string `json:"permissionFriendlyId"`
}
