package rest

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

var errJournalDatabaseAccess = errors.New("database journal filters require administrator access")

type journalCSV struct {
	table    models.CSVTable
	filter   csvFilter
	template *models.PathTemplate
}

// Resolve one project-scoped snapshot before opening a journal cursor. In particular,
// a missing source must never silently turn a filtered removal into a reset.
func (s *Rest) journalDataExists(r *http.Request, binding *models.CSVBinding, rules *models.RequestConditions) (*journalCSV, error) {
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 {
		return nil, errors.New("expected a valid project ID")
	}
	filter, err := parseCSVFilter(binding)
	if err != nil {
		return nil, err
	}
	owner := binding.SourceProjectID
	if owner == 0 {
		owner = project
	}
	var table models.CSVTable
	if binding.Kind == "database" {
		// Use the same permission as a project database source preview.
		if principal, ok := utils.PrincipalFromContext(r.Context()); !ok || principal.Role != "admin" {
			return nil, errJournalDatabaseAccess
		}
		store, ok := s.stubProvider.(databaseTableReader)
		if !ok {
			return nil, errors.New("database source storage unavailable")
		}
		// Fetch the entire bounded selection once. The request predicate is
		// evaluated locally and cannot turn into one database query per entry.
		table, err = store.SelectDatabaseRows(r.Context(), project, owner, binding.Name, exportSelection)
		if err != nil {
			return nil, errors.New("database source unavailable or exceeds snapshot limits")
		}
		table, err = table.ForLocalFilter()
		if err != nil {
			return nil, err
		}
	} else {
		data, err := s.readBoundCSV(r.Context(), project, owner, binding.Name)
		if err != nil {
			return nil, errors.New("CSV source unavailable")
		}
		table, err = data.Table()
		if err != nil {
			return nil, errors.New("invalid CSV source")
		}
	}
	for _, key := range filter.order {
		if len(table.Columns) != 0 && !slices.Contains(table.Columns, key.column) {
			return nil, errors.New("unknown order column in data-exists")
		}
	}
	match := &journalCSV{table: table, filter: filter}
	if rules != nil && rules.URL != nil {
		match.template = rules.URL.PathTemplate
	}
	return match, nil
}

func (m *journalCSV) NeedsRequestBody() bool { return m.filter.bodyFields() != 0 }

func (m *journalCSV) MatchRecord(ctx context.Context, entry models.RestRequestLog) (bool, error) {
	if m.filter.limit == 0 || m.filter.offset >= len(m.table.Rows) {
		return false, nil
	}
	meta := journalMetadata(entry, m.template)
	if fields := m.filter.bodyFields(); fields != 0 {
		if entry.BinaryBody != nil {
			meta.dataBody = &csvRequestBody{raw: *entry.BinaryBody}
		} else if entry.RequestBody != nil {
			meta.dataBody = &csvRequestBody{raw: []byte(*entry.RequestBody)}
		}
		if meta.dataBody != nil {
			if err := meta.prepareDataBody(fields); err != nil {
				return false, err
			}
		}
	}
	limit, skip := m.filter.page(meta)
	if limit == 0 || skip >= len(m.table.Rows) {
		return false, nil
	}
	if m.filter.predicate == nil {
		return true, nil
	}
	// Ordering cannot change existence after OFFSET. Stop at the first
	// qualifying row rather than sorting or copying all the matching rows.
	evaluate := m.filter.predicate.bind(m.table, meta)
	for i, row := range m.table.Rows {
		if i%256 == 0 && ctx.Err() != nil {
			return false, ctx.Err()
		}
		if evaluate(row) == csvTrue {
			if skip == 0 {
				return true, nil
			}
			skip--
		}
	}
	return false, nil
}

// Do not invent a default scheme, port or query string for unrecorded fields.
func recordedOriginOrURL(f *models.JournalFields, field string) (string, bool) {
	switch field {
	case "url":
		path, query, hasQuery := strings.Cut(f.URL, "?")
		decoded, err := url.PathUnescape(path)
		if hasQuery {
			decoded += "?" + query
		}
		return decoded, f.URL != "" && err == nil
	case "host":
		return f.Host, f.Host != ""
	case "scheme":
		return f.Scheme, f.Scheme != ""
	case "port":
		return strconv.Itoa(f.Port), f.Port != 0
	case "baseUrl":
		if f.Host == "" || f.Port == 0 || f.Scheme == "" {
			return "", false
		}
		host := net.JoinHostPort(f.Host, strconv.Itoa(f.Port))
		if f.Scheme == "http" && f.Port == 80 || f.Scheme == "https" && f.Port == 443 {
			host = strings.TrimSuffix(host, ":"+strconv.Itoa(f.Port))
		}
		return (&url.URL{Scheme: f.Scheme, Host: host}).String(), true
	}
	return "", false
}

func journalMetadata(entry models.RestRequestLog, template *models.PathTemplate) requestMetadata {
	fields := entry.RequestFields
	if fields == nil {
		fields = &models.JournalFields{}
	}
	meta := requestMetadata{
		recorded: fields, request: &http.Request{Method: entry.Method, Header: http.Header(fields.Headers)},
		path: entry.Path, segments: strings.Split(strings.TrimPrefix(entry.Path, "/"), "/"),
		query: fields.Query, cookies: fields.Cookies,
	}
	if template != nil {
		path, _, _ := strings.Cut(fields.URL, "?")
		if path == "" {
			path = entry.Path
		}
		meta.pathParameters = template.Values(path)
	}
	return meta
}
