package rest

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
)

// Interpret the supported SQL clauses over CSV cells in memory. Substituted
// request fields are comparison values and never become part of the grammar.
const csvIdentifier = `(?:"(?:[^"]|"")+"|[a-z_][a-z0-9_]*)`

var csvWindow = regexp.MustCompile(`(?i)^\s*(?:ORDER\s+BY\s+(` + csvIdentifier + `)(?:\s+(ASC|DESC))?)?\s*(?:LIMIT\s+([0-9]+))?\s*(?:OFFSET\s+([0-9]+))?\s*$`)

type csvFilter struct {
	predicate     *csvPredicate
	order         string
	desc          bool
	limit, offset int
}

func csvColumn(s string) string {
	if strings.HasPrefix(s, "\"") {
		return strings.ReplaceAll(s[1:len(s)-1], `""`, `"`)
	}
	return strings.ToLower(s)
}

func parseCSVFilter(binding *models.CSVBinding) (csvFilter, error) {
	var f csvFilter
	if !models.ValidCSVSourceName(binding.Name) {
		return f, errors.New("invalid CSV source name")
	}
	parser := csvPredicateParser{rest: strings.TrimSpace(binding.Where)}
	m := csvWindow.FindStringSubmatch(parser.rest)
	if m == nil {
		var err error
		f.predicate, err = parser.expression(1, 0)
		if err != nil {
			return f, err
		}
		m = csvWindow.FindStringSubmatch(parser.rest)
		if m == nil {
			return f, errors.New("expected ORDER BY, LIMIT, OFFSET or end of CSV filter")
		}
	}
	f.order, f.desc = csvColumn(m[1]), strings.EqualFold(m[2], "DESC")
	f.limit = -1
	for i, dest := range []*int{&f.limit, &f.offset} {
		if m[3+i] != "" {
			n, err := strconv.Atoi(m[3+i])
			if err != nil {
				return f, errors.New("invalid CSV limit or offset")
			}
			*dest = n
		}
	}
	return f, nil
}

func (f csvFilter) selectRows(table models.CSVTable, meta requestMetadata) models.CSVTable {
	result := table
	result.Rows = nil
	order := slices.Index(table.Columns, f.order)
	if f.order != "" && order < 0 {
		return result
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
	if order >= 0 {
		sort.SliceStable(result.Rows, func(i, j int) bool {
			a, b := result.Rows[i][order], result.Rows[j][order]
			cmp := table.Cell(order, a).Compare(table.Cell(order, b))
			if f.desc {
				return cmp > 0
			}
			return cmp < 0
		})
	}
	result.Rows = result.Rows[min(len(result.Rows), f.offset):]
	if f.limit >= 0 {
		result.Rows = result.Rows[:min(len(result.Rows), f.limit)]
	}
	return result
}

func csvCompare(cmp int, op string) bool {
	switch op {
	case "=", "==":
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

func (s *Rest) filterDataStubs(w http.ResponseWriter, r *http.Request, project int, path, escapedPath string, candidates []models.RestStub) ([]models.RestStub, map[int]models.CSVTable, map[int]string, error) {
	var tables map[string]models.CSVTable
	var selected map[int]models.CSVTable
	var meta requestMetadata
	var matchState func(models.RestStub) (bool, error)
	var stateMisses map[int]string
	eligible := candidates[:0]
	for _, stub := range candidates {
		if len(stub.StateMatchers()) > 0 {
			if matchState == nil {
				matchState = s.stateCandidateMatcher(w, r, project, path, escapedPath)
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
				tables = make(map[string]models.CSVTable)
				selected = make(map[int]models.CSVTable)
				meta = newRequestMetadata(r, path)
			}
			filter, err := parseCSVFilter(binding)
			if err != nil {
				return nil, nil, nil, err
			}
			table, loaded := tables[binding.Name]
			if !loaded {
				store, ok := s.stubProvider.(csvReader)
				if !ok {
					return nil, nil, nil, errors.New("CSV storage unavailable")
				}
				data, err := store.CSVContents(r.Context(), project, binding.Name)
				if err == nil {
					table, err = data.Table()
				}
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return nil, nil, nil, err
				}
				tables[binding.Name] = table
			}
			rows := filter.selectRows(table, meta.withStubPath(stub, escapedPath))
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

func csvTemplateValue(table models.CSVTable, part templatePart, limit int) (string, error) {
	if part.field == "csvCell" {
		i := slices.Index(table.Columns, part.key)
		if i < 0 || part.index >= len(table.Rows) {
			return "", nil
		}
		return table.Cell(i, table.Rows[part.index][i]).Text(), nil
	}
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
