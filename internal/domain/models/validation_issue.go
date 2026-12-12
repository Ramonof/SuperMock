package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

type ValidationIssue struct {
	HTTPMessage string `json:"httpMessage"`
	Within      string `json:"within"`
	Rule        string `json:"rule"`
	Field       string `json:"field,omitempty"`
}

type ValidationIssues []ValidationIssue

func (issues ValidationIssues) Value() (driver.Value, error) {
	if len(issues) == 0 {
		return nil, nil
	}
	data, err := json.Marshal(issues)
	return string(data), err
}

func (issues *ValidationIssues) Scan(value any) error {
	switch v := value.(type) {
	case nil:
		*issues = nil
		return nil
	case []byte:
		return json.Unmarshal(v, issues)
	case string:
		return json.Unmarshal([]byte(v), issues)
	default:
		return fmt.Errorf("unexpected validation issues type %T", value)
	}
}
