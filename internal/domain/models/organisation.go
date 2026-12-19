package models

type Organisation struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type OrganisationMember struct {
	ID       int               `json:"id,string"`
	Username string            `json:"username"`
	Role     string            `json:"role"`
	Email    string            `json:"emailAddress"`
	Links    map[string]string `json:"links"`
}
