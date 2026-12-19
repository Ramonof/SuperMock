package models

import "time"

// SourceMetadata contains no credentials, connection identifiers or row data.
type SourceMetadata struct {
	SourceEntry
	Version         int64          `json:"version"`
	LastUpdatedTime *time.Time     `json:"lastUpdatedTime,omitempty"`
	Driver          string         `json:"driver,omitempty"`
	RowCount        *int           `json:"rowCount,omitempty"`
	Columns         []SourceColumn `json:"columnsMetadata,omitempty"`
}

type SourceColumn struct {
	Name string           `json:"name"`
	Type SourceColumnType `json:"type"`
}

type SourceColumnType struct {
	Name   string `json:"name"`
	Format string `json:"format,omitempty"`
	Locale string `json:"locale,omitempty"`
}
