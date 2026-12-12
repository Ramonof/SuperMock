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

var csvWhere = regexp.MustCompile(`(?i)^\s*(?:(` + csvIdentifier + `)\s*(==|=|<>|!=|<=|>=|<|>)\s*'((?:''|[^'])*)')?\s*(?:ORDER\s+BY\s+(` + csvIdentifier + `)(?:\s+(ASC|DESC))?)?\s*(?:LIMIT\s+([0-9]+))?\s*(?:OFFSET\s+([0-9]+))?\s*$`)

type csvFilter struct {
	column, op, operand, order string
	ref                        *templatePart
	desc                       bool
	limit, offset              int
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
	m := csvWhere.FindStringSubmatch(binding.Where)
	if m == nil {
		return f, errors.New("expected a CSV column comparison, optionally followed by ORDER BY, LIMIT and OFFSET")
	}
	f.column, f.op, f.operand = csvColumn(m[1]), m[2], strings.ReplaceAll(m[3], "''", "'")
	if strings.Contains(f.operand, "{{") {
		raw, ok := strings.CutPrefix(f.operand, "{{")
		raw, closed := strings.CutSuffix(raw, "}}")
		var field templatePart
		if !ok || !closed || field.parseRequestField(raw) != nil || field.field == "body" || field.field == "bodyAsBase64" {
			return f, errors.New("CSV lookup expects a request metadata field or a literal string")
		}
		f.ref = &field
	}
	f.order, f.desc = csvColumn(m[4]), strings.EqualFold(m[5], "DESC")
	f.limit = -1
	for i, dest := range []*int{&f.limit, &f.offset} {
		if m[6+i] != "" {
			n, err := strconv.Atoi(m[6+i])
			if err != nil {
				return f, errors.New("invalid CSV limit or offset")
			}
			*dest = n
		}
	}
	return f, nil
}

func (f csvFilter) selectRows(table models.CSVTable, meta requestMetadata) models.CSVTable {
	result := models.CSVTable{Columns: table.Columns}
	column, order := slices.Index(table.Columns, f.column), slices.Index(table.Columns, f.order)
	if (f.column != "" && column < 0) || (f.order != "" && order < 0) {
		return result
	}
	operand := f.operand
	if f.ref != nil {
		var present bool
		operand, present = meta.lookup(*f.ref)
		if !present {
			return result
		}
	}
	for _, row := range table.Rows {
		if column >= 0 && !csvCompare(row[column], f.op, operand) {
			continue
		}
		result.Rows = append(result.Rows, row)
	}
	if order >= 0 {
		sort.SliceStable(result.Rows, func(i, j int) bool {
			a, b := result.Rows[i][order], result.Rows[j][order]
			if f.desc {
				return a > b
			}
			return a < b
		})
	}
	result.Rows = result.Rows[min(len(result.Rows), f.offset):]
	if f.limit >= 0 {
		result.Rows = result.Rows[:min(len(result.Rows), f.limit)]
	}
	return result
}

func csvCompare(a, op, b string) bool {
	switch op {
	case "=", "==":
		return a == b
	case "!=", "<>":
		return a != b
	case "<":
		return a < b
	case ">":
		return a > b
	case "<=":
		return a <= b
	case ">=":
		return a >= b
	}
	return false
}

func (s *Rest) filterCSVStubs(r *http.Request, project int, path string, candidates []models.RestStub) ([]models.RestStub, map[int]models.CSVTable, error) {
	var tables map[string]models.CSVTable
	var selected map[int]models.CSVTable
	var meta requestMetadata
	eligible := candidates[:0]
	for _, stub := range candidates {
		if binding := stub.CSVBinding(); binding != nil {
			if tables == nil {
				tables = make(map[string]models.CSVTable)
				selected = make(map[int]models.CSVTable)
				meta = newRequestMetadata(r, path)
			}
			filter, err := parseCSVFilter(binding)
			if err != nil {
				return nil, nil, err
			}
			table, loaded := tables[binding.Name]
			if !loaded {
				store, ok := s.stubProvider.(csvReader)
				if !ok {
					return nil, nil, errors.New("CSV storage unavailable")
				}
				data, err := store.CSVContents(r.Context(), project, binding.Name)
				if err == nil {
					table, err = models.ParseCSVTable(data)
				}
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return nil, nil, err
				}
				tables[binding.Name] = table
			}
			rows := filter.selectRows(table, meta)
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
	return eligible, selected, nil
}

func csvTemplateValue(table models.CSVTable, part templatePart, limit int) (string, error) {
	if part.field == "csvCell" {
		i := slices.Index(table.Columns, part.key)
		if i < 0 || part.index >= len(table.Rows) {
			return "", nil
		}
		return table.Rows[part.index][i], nil
	}
	var out strings.Builder
	out.WriteByte('[')
	for i, row := range table.Rows {
		item := make(map[string]string, len(row))
		for j, v := range row {
			item[table.Columns[j]] = v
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
