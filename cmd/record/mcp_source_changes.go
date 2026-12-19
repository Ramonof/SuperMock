package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"strings"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

type sourceDefinition struct {
	Type       string                `json:"type" jsonschema:"CSV or DATABASE"`
	Name       string                `json:"name,omitempty" jsonschema:"Required on creation. On update this is the new name."`
	Columns    []models.SourceColumn `json:"columnsMetadata,omitempty" jsonschema:"Ordered CSV columns. Each has a name and a type object with name and optional format."`
	Rows       [][]string            `json:"rows,omitempty" jsonschema:"CSV rows in column order. To replace rows also supply columnsMetadata."`
	Connection string                `json:"databaseConnection,omitempty" jsonschema:"Existing database connection UUID for creation only"`
	Schema     string                `json:"schema,omitempty" jsonschema:"Database schema for creation only"`
	Table      string                `json:"tableName,omitempty" jsonschema:"Database table or view for creation only"`
}

type sourceCreate struct {
	apiTarget
	Source sourceDefinition `json:"dataSource"`
}
type sourceUpdate struct {
	sourceTarget
	Source sourceDefinition `json:"dataSource"`
}
type sourceUpload struct {
	sourceTarget
	Data string `json:"csvData" jsonschema:"Full CSV with header. Existing column types still apply."`
}

func (t *mcpTools) sourceChanges() {
	registerTool(t, "create_data_source", "Create a CSV source or bind an existing database connection to a table in a project. Use list_data_sources to find its directory ID.", addTool, t.createSource)
	registerTool(t, "update_data_source", "Rename a CSV or database source or replace CSV rows and column metadata. Database connections cannot be changed here.", changeTool, t.updateSource)
	registerTool(t, "update_data_source_data", "Replace CSV contents while keeping the configured column types.", changeTool, func(ctx context.Context, in sourceUpload) (any, error) {
		if _, err := models.ParseCSVTable(in.Data); err != nil {
			return nil, err
		}
		return t.changeSource(ctx, in.sourceTarget, "PUT", models.CSVSourceChange{Contents: &in.Data})
	})
	registerTool(t, "delete_data_source", "Delete one source binding and its grants. Does not drop the external table.", changeTool, func(ctx context.Context, in sourceTarget) (any, error) {
		return t.changeSource(ctx, in, "DELETE", nil)
	})
}

func (d sourceDefinition) hasDatabaseFields() bool {
	return d.Connection != "" || d.Schema != "" || d.Table != ""
}

func (d sourceDefinition) csvChange(create bool) (models.CSVSourceChange, error) {
	var change models.CSVSourceChange
	if d.hasDatabaseFields() {
		return change, errors.New("CSV sources cannot have database settings")
	}
	if !create && d.Name != "" {
		change.Name = &d.Name
	}
	if !create && d.Rows == nil && d.Columns == nil && change.Name != nil {
		return change, nil
	}
	if len(d.Columns) < 1 || len(d.Columns) > 128 || d.Rows == nil || len(d.Rows) > 10000 {
		return change, errors.New("provide 1 to 128 columnsMetadata and up to 10000 rows")
	}
	header := make([]string, len(d.Columns))
	change.Types = models.CSVColumnTypes{}
	for i, col := range d.Columns {
		header[i] = col.Name
		key := strings.ToLower(strings.TrimSpace(col.Name))
		change.Types[key] = models.CSVColumnType{Type: strings.ToUpper(col.Type.Name), Format: col.Type.Format, Locale: col.Type.Locale}
	}
	var buf strings.Builder
	writer := csv.NewWriter(&buf)
	_ = writer.Write(header)
	for _, row := range d.Rows {
		if len(row) != len(header) {
			return change, errors.New("CSV row width differs from columnsMetadata")
		}
		if len(row) == 1 && row[0] == "" {
			writer.Flush()
			buf.WriteString("\"\"\n")
		} else {
			_ = writer.Write(row)
		}
		if buf.Len() > models.MaxCSVBytes {
			return change, errors.New("CSV exceeds 2 MiB")
		}
	}
	writer.Flush()
	data := buf.String()
	if _, err := (models.CSVSourceData{Contents: data, ColumnTypes: change.Types}).Table(); err != nil {
		return change, err
	}
	change.Contents = &data
	return change, nil
}

func (t *mcpTools) createSource(ctx context.Context, in sourceCreate) (any, error) {
	project, err := in.path()
	if err != nil {
		return nil, err
	}
	d := in.Source
	if !models.ValidCSVSourceName(d.Name) {
		return nil, errors.New("invalid source name")
	}
	kind := strings.ToUpper(d.Type)
	var payload any
	switch kind {
	case "CSV":
		payload, err = d.csvChange(true)
	case "DATABASE":
		if d.Columns != nil || d.Rows != nil {
			return nil, errors.New("database sources cannot contain CSV settings")
		}
		table := dbsource.Table{Name: d.Name, ConnectionID: d.Connection, Schema: d.Schema, Relation: d.Table}
		err = table.Validate()
		payload = table
	default:
		return nil, errors.New("expected source type CSV or DATABASE")
	}
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	path := project + "/" + strings.ToLower(kind) + "-sources/" + d.Name
	if err = t.request(ctx, "POST", path, body, nil); err != nil {
		return nil, err
	}
	return map[string]string{"name": d.Name, "type": kind, "mockApiId": in.MockAPIID}, nil
}

func (t *mcpTools) updateSource(ctx context.Context, in sourceUpdate) (any, error) {
	d := in.Source
	if d.Name != "" && !models.ValidCSVSourceName(d.Name) {
		return nil, errors.New("invalid source name")
	}
	switch strings.ToUpper(d.Type) {
	case "CSV":
		change, err := d.csvChange(false)
		if err != nil {
			return nil, err
		}
		return t.changeSource(ctx, in.sourceTarget, "PUT", change)
	case "DATABASE":
		if d.Name == "" || d.hasDatabaseFields() || d.Columns != nil || d.Rows != nil {
			return nil, errors.New("only a new database source name is supported")
		}
		return t.changeSource(ctx, in.sourceTarget, "PUT", map[string]string{"name": d.Name})
	default:
		return nil, errors.New("expected source type CSV or DATABASE")
	}
}

func (t *mcpTools) changeSource(ctx context.Context, target sourceTarget, method string, payload any) (any, error) {
	path, err := target.path()
	if err != nil {
		return nil, err
	}
	var body []byte
	if payload != nil {
		meta, err := t.admin.sourceMetadata(ctx, target)
		if err != nil {
			return nil, err
		}
		_, csv := payload.(models.CSVSourceChange)
		if csv != (meta.Kind == "csv") {
			return nil, errors.New("source type does not match dataSourceId")
		}
		body, err = json.Marshal(payload)
		if err != nil {
			return nil, err
		}
	}
	if err := t.request(ctx, method, path, body, nil); err != nil {
		return nil, err
	}
	return map[string]string{"dataSourceId": target.ID}, nil
}
