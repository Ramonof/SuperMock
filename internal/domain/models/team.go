package models

type Team struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Members []int  `json:"members"`
}

type DirectoryUser struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
}

type TeamDirectory struct {
	Teams []Team          `json:"teams"`
	Users []DirectoryUser `json:"users"`
}
