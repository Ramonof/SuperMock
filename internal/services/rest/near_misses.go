package rest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"

	"SuperStub/internal/domain/models"
)

// Capture diagnostics while we still have the request and the actual outcome
// of body/scenario selection. Looking at a journal entry never reruns a stub.
func nearestStubs(r *http.Request, path string, target requestTarget, stubs []models.RestStub, rejectedBodies map[int]string, dataRows map[int]models.CSVTable, stateMisses map[int]string) models.NearMisses {
	type candidate struct {
		miss     models.NearMiss
		distance float64
		priority int32
	}
	const limit = 3
	best := make([]candidate, 0, limit+1)
	query := r.URL.Query()
	for _, stub := range stubs {
		miss := models.NearMiss{StubID: stub.ID, Name: stub.Name, Path: stub.Path, Method: stub.Method}
		var distance float64
		if !matchesStubURL(stub, path, target) {
			distance = 1
			expected, actual := stub.Path, path
			field := "path"
			if rule := stub.URLCondition(); rule != nil {
				field = "URL"
				expected, actual = rule.EqualTo, target.full
				if rule.PathTemplate != nil {
					expected, actual = rule.PathTemplate.Template, target.path
					field = "path template"
				}
			}
			distance += routeDifference(expected, actual)
			miss.Differences = append(miss.Differences, field)
		}
		if stub.Method != "ANY" && stub.Method != r.Method {
			miss.Differences = append(miss.Differences, "method")
		}
		if !matchesQuery(stub.QueryParams, query) {
			var expected map[string]string
			if json.Unmarshal([]byte(stub.QueryParams), &expected) != nil {
				miss.Differences = append(miss.Differences, "query")
			}
			for key, want := range expected {
				if !slices.Contains(query[key], want) {
					miss.Differences = append(miss.Differences, "query "+key)
				}
			}
		}
		miss.Differences = append(miss.Differences, stub.RequestConditions.MismatchedRequestFields(r)...)
		if rows, evaluated := dataRows[stub.ID]; evaluated && len(rows.Rows) == 0 && !stub.CSVBinding().AllowEmpty {
			label := "CSV source "
			if stub.CSVBinding().Kind == "database" {
				label = "database source "
			}
			miss.Differences = append(miss.Differences, label+stub.CSVBinding().Name)
		}
		if reason := stateMisses[stub.ID]; reason != "" {
			miss.Differences = append(miss.Differences, reason)
		}
		if difference := rejectedBodies[stub.ID]; difference != "" {
			miss.Differences = append(miss.Differences, difference)
		} else if len(miss.Differences) == 0 && stub.ScenarioRule() != nil {
			miss.Differences = append(miss.Differences, "scenario state")
		}
		distance += float64(len(miss.Differences))
		sort.Strings(miss.Differences)
		best = append(best, candidate{miss, distance, stub.EffectivePriority()})
		sort.Slice(best, func(i, j int) bool {
			if best[i].distance != best[j].distance {
				return best[i].distance < best[j].distance
			}
			if best[i].priority != best[j].priority {
				return best[i].priority < best[j].priority
			}
			return best[i].miss.StubID < best[j].miss.StubID
		})
		if len(best) > limit {
			best = best[:limit]
		}
	}
	var result models.NearMisses
	for _, c := range best {
		miss := c.miss
		miss.Name = diagnosticLabel(miss.Name)
		miss.Path = diagnosticLabel(miss.Path)
		const fieldLimit = 12
		if n := len(miss.Differences); n > fieldLimit {
			miss.Differences = append(miss.Differences[:fieldLimit], fmt.Sprintf("%d more fields", n-fieldLimit))
		}
		for i, field := range miss.Differences {
			miss.Differences[i] = diagnosticLabel(field)
		}
		result = append(result, miss)
	}
	return result
}

func diagnosticLabel(s string) string {
	const maxBytes = 256
	if len(s) <= maxBytes {
		return s
	}
	return strings.ToValidUTF8(s[:maxBytes], "") + "…"
}

// Unchanged prefix and suffix distinguish a one-character typo from an
// unrelated path without a quadratic edit-distance calculation per stub.
func routeDifference(expected, actual string) float64 {
	size := max(len(expected), len(actual))
	if size == 0 {
		return 0
	}
	prefix := 0
	for prefix < len(expected) && prefix < len(actual) && expected[prefix] == actual[prefix] {
		prefix++
	}
	expected, actual = expected[prefix:], actual[prefix:]
	for len(expected) > 0 && len(actual) > 0 && expected[len(expected)-1] == actual[len(actual)-1] {
		expected = expected[:len(expected)-1]
		actual = actual[:len(actual)-1]
	}
	return float64(max(len(expected), len(actual))) / float64(size)
}
