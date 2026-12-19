package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

func TestMCPSourceChanges(t *testing.T) {
	const conn = "00a1a51c-e1ab-4eff-a9bb-017e35f3aedb"
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/projects/2/database-sources/stock":
			var d dbsource.Table
			if json.NewDecoder(r.Body).Decode(&d) != nil || d.Name != "stock" || d.ConnectionID != conn || d.Schema != "dbo" || d.Relation != "products" {
				t.Error(d)
			}
		case "POST /api/v1/projects/2/csv-sources/stock":
			var change models.CSVSourceChange
			if json.NewDecoder(r.Body).Decode(&change) != nil || change.Name != nil || change.Contents == nil || *change.Contents != "Sku,qty\n\"a,b\",1\n" || change.Types["qty"].Type != "INTEGER" {
				t.Error(change)
			}
		case "GET /api/v1/data-sources/7/metadata":
			fmt.Fprint(w, `{"dataSource":{"id":7,"kind":"database"}}`)
		case "PUT /api/v1/data-sources/7":
			var change map[string]any
			if json.NewDecoder(r.Body).Decode(&change) != nil || len(change) != 1 || change["name"] != "new" {
				t.Error(change)
			}
		case "DELETE /api/v1/data-sources/7":
			w.WriteHeader(204)
		default:
			t.Error(r.Method, r.URL)
		}
	})
	db := map[string]any{"type": "DATABASE", "name": "stock", "databaseConnection": conn, "schema": "dbo", "tableName": "products"}
	s.call("create_data_source", map[string]any{"mockApiId": "2", "dataSource": db}, false)
	s.call("update_data_source", map[string]any{"dataSourceId": "7", "dataSource": db}, true)
	s.call("update_data_source", map[string]any{"dataSourceId": "7", "dataSource": map[string]any{"type": "DATABASE", "name": "new"}}, false)
	s.call("update_data_source_data", map[string]any{"dataSourceId": "7", "csvData": "sku\none\n"}, true)
	cols := []models.SourceColumn{{Name: "Sku", Type: models.SourceColumnType{Name: "STRING"}}, {Name: "qty", Type: models.SourceColumnType{Name: "integer"}}}
	input := map[string]any{"type": "CSV", "name": "stock", "columnsMetadata": cols, "rows": [][]string{{"a,b", "1"}}}
	create := map[string]any{"mockApiId": "2", "dataSource": input}
	s.call("create_data_source", create, false)
	for _, row := range [][]string{{"a", "bad"}, {"a"}, {"a", "2", "b"}} {
		input["rows"] = [][]string{row}
		s.call("create_data_source", create, true)
	}
	input["rows"] = [][]string{{"a", "1"}}
	input["name"] = "../projects"
	s.call("create_data_source", create, true)
	s.call("delete_data_source", map[string]any{"dataSourceId": "7"}, false)
	s.call("delete_data_source", map[string]any{"dataSourceId": "../7"}, true)
}

func TestMCPSourceSingleEmptyValue(t *testing.T) {
	d := sourceDefinition{Columns: []models.SourceColumn{{Name: "sku", Type: models.SourceColumnType{Name: "STRING"}}}, Rows: [][]string{{""}, {"x"}}}
	change, err := d.csvChange(true)
	if err != nil || change.Contents == nil || !strings.Contains(*change.Contents, "\n\"\"\n") {
		t.Fatal(change, err)
	}
}
