package models

import (
	"encoding/json"
	"time"
)

type ProjectVersion struct {
	ID        int64     `json:"id,string"`
	CreatedAt time.Time `json:"created_at"`
	Actor     *string   `json:"actor,omitempty"`
	Baseline  bool      `json:"baseline"`
	Count     int       `json:"change_count"`
}

type VersionChange struct {
	CurrentSide string          `json:"current_side,omitempty"`
	Asset       string          `json:"asset"`
	Key         string          `json:"key"`
	Name        string          `json:"name"`
	Action      string          `json:"action"`
	Before      json.RawMessage `json:"before,omitempty"`
	After       json.RawMessage `json:"after,omitempty"`
}

type VersionDiff struct {
	Head    int64           `json:"head,string"`
	Changes []VersionChange `json:"changes"`
}

type VersionRestore struct {
	Scope   string `json:"scope,omitempty"`
	Head    int64  `json:"head,string"`
	Asset   string `json:"asset"`
	Key     string `json:"key"`
	Side    string `json:"side"`
	Compare string `json:"compare,omitempty"`
}
