package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Inventory from https://docs.wiremock.io/ai-mcp/mcp-tools. Keep access
// classifications independent of the server registration code.
func TestMCPToolInventory(t *testing.T) {
	read := strings.Fields(`who_am_i search_api_templates search_my_mock_apis search_stub_mappings search_request_journal
 get_recording_status list_data_sources get_data_source get_data_source_data
 get_mock_api_settings look_up_documentation`)
	add := strings.Fields(`create_mock_api create_mock_api_from_template import_stubs_to_mock_api create_data_source pull`)
	change := strings.Fields(`delete_mock_api reset_state clear_mock_api update_stub_mapping delete_stub_mapping
 push reset_request_journal start_recording stop_recording capture_record_event
 update_data_source update_data_source_data delete_data_source make_http_request update_mock_api_settings`)
	all := slices.Concat(read, add, change)
	dir := "--file-dir=" + t.TempDir()
	for _, tc := range []struct {
		name           string
		flags, exclude []string
	}{
		{"default", nil, []string{"push", "pull"}},
		{"files", []string{dir}, nil},
		{"read-only", []string{dir, "--read-only"}, slices.Concat(add, change)},
		{"disabled", []string{dir, "--disabled-tools=" + strings.Join(all, ",")}, all},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected API request") }, tc.flags...)
			page, err := s.ListTools(s.ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			expected := map[string]bool{}
			for _, name := range all {
				if !slices.Contains(tc.exclude, name) {
					expected[name] = true
				}
			}
			for _, tool := range page.Tools {
				if !expected[tool.Name] {
					t.Fatalf("unexpected or duplicate tool %q", tool.Name)
				}
				delete(expected, tool.Name)
				a := tool.Annotations
				if a == nil || a.ReadOnlyHint != slices.Contains(read, tool.Name) || a.DestructiveHint == nil || *a.DestructiveHint != slices.Contains(change, tool.Name) {
					t.Fatalf("incorrect access hints for %s", tool.Name)
				}
			}
			if len(expected) > 0 {
				t.Fatal("missing tools", expected)
			}
		})
	}
}
