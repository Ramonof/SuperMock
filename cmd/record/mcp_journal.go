package main

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
)

type journalSearch struct {
	apiTarget
	Method          string `json:"method,omitempty" jsonschema:"Regular expression for the HTTP method"`
	URL             string `json:"url,omitempty" jsonschema:"Regular expression for the request path without the query"`
	ClientIPPattern string `json:"clientIpPattern,omitempty" jsonschema:"Regular expression for the recorded direct connection IP address"`
	HeaderName      string `json:"headerName,omitempty" jsonschema:"Name of a captured request header"`
	HeaderValue     string `json:"headerValuePattern,omitempty" jsonschema:"Regular expression for the named header value"`
	Body            string `json:"bodyPattern,omitempty" jsonschema:"Regular expression for the captured raw request body"`
	JSONPath        string `json:"bodyJsonPath,omitempty" jsonschema:"JSONPath to match in the captured request body"`
	JSONValue       string `json:"bodyJsonPathValuePattern,omitempty" jsonschema:"Regular expression for the JSONPath result"`
	Limit           *int   `json:"limit,omitempty" jsonschema:"Maximum matching rows (1 to 500, default 100)"`
}

func (t *mcpTools) journal() {
	registerTool(t, "search_request_journal", "Search HTTP request summaries, newest first. Client IP, header and body filters require capture to have been enabled when the request was served.", readTool, t.searchJournal)
	registerTool(t, "reset_request_journal", "Delete all HTTP and gRPC request history in this project.", changeTool, func(ctx context.Context, in apiTarget) (any, error) {
		base, err := in.path()
		if err != nil {
			return nil, err
		}
		if err := t.request(ctx, "DELETE", base+"/stub-requests", nil, nil); err != nil {
			return nil, err
		}
		return map[string]bool{"journalReset": true}, nil
	})
	registerTool(t, "reset_state", "Reset the project's scenarios and dynamic state without deleting mappings or journal entries.", changeTool, func(ctx context.Context, in apiTarget) (any, error) {
		base, err := in.path()
		if err != nil {
			return nil, err
		}
		if err := t.request(ctx, "POST", base+"/scenarios/reset?scope=project", nil, nil); err != nil {
			return nil, err
		}
		return map[string]bool{"stateReset": true}, nil
	})
}

func (t *mcpTools) searchJournal(ctx context.Context, in journalSearch) (any, error) {
	base, err := in.path()
	if err != nil {
		return nil, err
	}
	if (in.HeaderName == "") != (in.HeaderValue == "") {
		return nil, errors.New("provide headerName and headerValuePattern together")
	}
	if in.JSONValue != "" && in.JSONPath == "" {
		return nil, errors.New("bodyJsonPathValuePattern requires bodyJsonPath")
	}
	limit := 100
	if in.Limit != nil {
		limit = *in.Limit
	}
	if limit < 1 || limit > 500 {
		return nil, errors.New("limit must be between 1 and 500")
	}
	if in.Method == "" {
		in.Method = ".*"
	}
	query := map[string]any{"methodPattern": in.Method}
	if in.URL != "" {
		query["pathPattern"] = in.URL
	}
	if in.ClientIPPattern != "" {
		query["clientIp"] = map[string]string{"matches": in.ClientIPPattern}
	}
	if in.HeaderName != "" {
		query["headers"] = map[string]any{in.HeaderName: map[string]string{"matches": in.HeaderValue}}
	}
	var patterns []map[string]any
	if in.Body != "" {
		patterns = append(patterns, map[string]any{"matches": in.Body})
	}
	if in.JSONPath != "" {
		var path any = in.JSONPath
		if in.JSONValue != "" {
			path = map[string]string{"expression": in.JSONPath, "matches": in.JSONValue}
		}
		patterns = append(patterns, map[string]any{"matchesJsonPath": path})
	}
	if len(patterns) > 0 {
		query["bodyPatterns"] = patterns
	}
	data, err := json.Marshal(query)
	if err != nil {
		return nil, err
	}
	var rows []json.RawMessage
	if err := t.request(ctx, "POST", base+"/stub-requests?limit="+strconv.Itoa(limit), data, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []json.RawMessage{}
	}
	return map[string]any{"requests": rows}, nil
}
