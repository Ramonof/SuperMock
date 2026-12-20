package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

// Interpret the supported SQL clauses over CSV cells in memory. Substituted
// request fields are comparison values and never become part of the grammar.
const csvIdentifier = `(?:"(?:[^"]|"")+"|[a-z_][a-z0-9_]*)`

var csvOrderBy = regexp.MustCompile(`(?i)^ORDER\s+BY\s+`)
var csvOrderModifiers = regexp.MustCompile(`(?i)^(?:(ASC|DESC)\b\s*)?(?:NULLS\s+(FIRST|LAST)\b)?`)

type csvFilter struct {
	predicate           *csvPredicate
	order               []csvSortKey
	limit, offset       int
	limitRef, offsetRef *templatePart
}

// Keep the SQL token until binding so "sku" and sku remain distinguishable.
type csvColumn string

func (c csvColumn) index(table models.CSVTable) int {
	return table.ColumnIndex(c.name(), strings.HasPrefix(string(c), "\""))
}

func (c csvColumn) name() string {
	s := string(c)
	if strings.HasPrefix(s, "\"") {
		return strings.ReplaceAll(s[1:len(s)-1], `""`, `"`)
	}
	return strings.ToLower(s)
}

func parseCSVFilter(binding *models.CSVBinding) (csvFilter, error) {
	var f csvFilter
	if binding.Kind != "" && binding.Kind != "csv" && binding.Kind != "database" {
		return f, errors.New("unknown source kind")
	}
	if binding.SourceProjectID < 0 {
		return f, errors.New("invalid source project ID")
	}
	if !models.ValidCSVSourceName(binding.Name) {
		return f, errors.New("invalid CSV source name")
	}
	parser := csvPredicateParser{rest: strings.TrimSpace(binding.Where)}
	if parser.rest != "" && !csvOrderBy.MatchString(parser.rest) && !csvPageStart.MatchString(parser.rest) {
		var err error
		f.predicate, err = parser.expression(1, 0)
		if err != nil {
			return f, err
		}
	}
	if prefix := csvOrderBy.FindString(parser.rest); prefix != "" {
		parser.advance(len(prefix))
		for {
			if len(f.order) >= 128 {
				return f, errors.New("ORDER BY exceeds the CSV limit of 128 columns")
			}
			key, err := parser.sortKey()
			if err != nil {
				return f, err
			}
			f.order = append(f.order, key)
			if !strings.HasPrefix(parser.rest, ",") {
				break
			}
			parser.advance(1)
		}
	}
	var err error
	f.limit, f.limitRef, err = parser.pageBound("LIMIT", -1)
	if err != nil {
		return f, err
	}
	f.offset, f.offsetRef, err = parser.pageBound("OFFSET", 0)
	if err != nil {
		return f, err
	}
	if parser.rest != "" {
		return f, errors.New("expected ORDER BY, LIMIT, OFFSET or end of CSV filter")
	}
	return f, nil
}

func (f csvFilter) selectRows(table models.CSVTable, meta requestMetadata) models.CSVTable {
	result := table
	result.Rows = nil
	f.limit, f.offset = f.page(meta)
	if f.limit == 0 || f.offset >= len(table.Rows) {
		return result
	}
	for _, key := range f.order {
		if !key.valid(table) {
			return result
		}
	}
	var evaluate func([]string) csvTruth
	if f.predicate != nil {
		evaluate = f.predicate.bind(table, meta)
	}
	for _, row := range table.Rows {
		if evaluate != nil && evaluate(row) != csvTrue {
			continue
		}
		result.Rows = append(result.Rows, row)
	}
	f.sortRows(table, meta, result.Rows)
	result.Rows = result.Rows[min(len(result.Rows), f.offset):]
	if f.limit >= 0 {
		result.Rows = result.Rows[:min(len(result.Rows), f.limit)]
	}
	return result
}

func csvCompare(cmp int, op string) bool {
	switch op {
	case "=", "==", csvSame:
		return cmp == 0
	case "!=", "<>":
		return cmp != 0
	case "<":
		return cmp < 0
	case ">":
		return cmp > 0
	case "<=":
		return cmp <= 0
	case ">=":
		return cmp >= 0
	}
	return false
}

func (s *Rest) filterDataStubs(w http.ResponseWriter, r *http.Request, project int, path, escapedPath string, candidates []models.RestStub, guards *stateGuards) ([]models.RestStub, map[int]models.CSVTable, map[int]string, error) {
	type sourceKey struct {
		project int
		name    string
	}
	var tables map[sourceKey]models.CSVTable
	var selected map[int]models.CSVTable
	var meta requestMetadata
	var matchState func(models.RestStub) (bool, error)
	var stateMisses map[int]string
	eligible := candidates[:0]
	for _, stub := range candidates {
		if len(stub.StateMatchers()) > 0 {
			if matchState == nil {
				matchState = s.stateCandidateMatcher(w, r, project, path, escapedPath, guards)
			}
			accepted, err := matchState(stub)
			if err != nil {
				return nil, nil, nil, err
			}
			if !accepted {
				if stateMisses == nil {
					stateMisses = make(map[int]string)
				}
				stateMisses[stub.ID] = "dynamic state"
				continue
			}
		}
		if binding := stub.CSVBinding(); binding != nil {
			if tables == nil {
				tables = make(map[sourceKey]models.CSVTable)
				selected = make(map[int]models.CSVTable)
				meta = newRequestMetadata(r, path)
			}
			filter, err := parseCSVFilter(binding)
			if err != nil {
				return nil, nil, nil, err
			}
			if err := filter.prepareRequest(&meta, r); err != nil {
				return nil, nil, nil, err
			}
			boundMeta := meta.withStubPath(stub, escapedPath)
			var rows models.CSVTable
			owner := binding.SourceProjectID
			if owner == 0 {
				owner = project
			}
			if local, ok := s.stubProvider.(*playbackStore); ok {
				key := sourceKey{owner, binding.Name}
				table, loaded := tables[key]
				if !loaded {
					lookup := local.sources[binding.Name]
					if lookup == nil || binding.Kind == "database" || binding.SourceProjectID != 0 {
						continue
					}
					table, loaded = lookup()
					if !loaded {
						continue
					}
					tables[key] = table
				}
				rows = filter.selectRows(table, boundMeta)
			} else if binding.Kind == "database" {
				store, ok := s.stubProvider.(databaseTableReader)
				if !ok {
					return nil, nil, nil, errors.New("database source storage unavailable")
				}
				rows, err = store.SelectDatabaseRows(r.Context(), project, owner, binding.Name, func(driver, table string) dbsource.Selection {
					return filter.databaseSelection(boundMeta, driver, table)
				})
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return nil, nil, nil, err
				}
			} else {
				key := sourceKey{owner, binding.Name}
				table, loaded := tables[key]
				if !loaded {
					data, err := s.readBoundCSV(r.Context(), project, owner, binding.Name)
					if err == nil {
						table, err = data.Table()
					}
					if err != nil && !errors.Is(err, sql.ErrNoRows) {
						return nil, nil, nil, err
					}
					tables[key] = table
				}
				rows = filter.selectRows(table, boundMeta)
			}
			selected[stub.ID] = rows
			if len(rows.Rows) == 0 && !binding.AllowEmpty {
				continue
			}
		}
		eligible = append(eligible, stub)
		if !stub.HasBodyPatterns() && stub.ScenarioRule() == nil {
			break
		}
	}
	return eligible, selected, stateMisses, nil
}

type databaseTableReader interface {
	SelectDatabaseRows(context.Context, int, int, string, dbsource.BuildSelection) (models.CSVTable, error)
}

func (s *Rest) readBoundCSV(ctx context.Context, project, owner int, name string) (models.CSVSourceData, error) {
	if project == owner {
		if store, ok := s.stubProvider.(csvReader); ok {
			return store.CSVContents(ctx, project, name)
		}
	} else if store, ok := s.stubProvider.(sharedCSVReader); ok {
		return store.SharedCSVContents(ctx, project, owner, name)
	}
	return models.CSVSourceData{}, errors.New("CSV storage unavailable")
}

func csvTemplateValue(table models.CSVTable, part templatePart, limit int) (string, error) {
	if part.field == "csvCell" {
		i := table.ColumnIndex(part.key, true)
		if i < 0 || part.index >= len(table.Rows) {
			return "", nil
		}
		return table.Cell(i, table.Rows[part.index][i]).Text(), nil
	}
	return encodeDataRows(table, limit)
}

func encodeDataRows(table models.CSVTable, limit int) (string, error) {
	var out strings.Builder
	out.WriteByte('[')
	for i, row := range table.Rows {
		item := make(map[string]any, len(row))
		for j, v := range row {
			item[table.Columns[j]] = table.Cell(j, v).JSON()
		}
		data, err := json.Marshal(item)
		if err != nil {
			return "", err
		}
		if i > 0 {
			out.WriteByte(',')
		}
		if out.Len()+len(data)+1 > limit {
			return "", errors.New("CSV selection exceeds response size limit")
		}
		out.Write(data)
	}
	out.WriteByte(']')
	return out.String(), nil
}

// Decode the selected rows once per request in the same representation as other template collections.
func (r *templateRenderer) dataItems() (any, error) {
	if r.contract != nil {
		return nil, errors.New("no data source on validation errors")
	}
	if !r.rowDocument.parsed {
		data, err := encodeDataRows(r.rows, maxTemplateOutput)
		if err != nil {
			return nil, err
		}
		if err := r.rowDocument.parse(data); err != nil {
			return nil, err
		}
	}
	return r.rowDocument.value, nil
}
