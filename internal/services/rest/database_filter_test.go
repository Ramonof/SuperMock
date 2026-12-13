package rest

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestExternalFilterBindsRequestValuesAndQuotesColumns(t *testing.T) {
	const where = `"Unit Price" BETWEEN 1 AND '{{request.query.max}}' AND (id NOT IN (2,NULL) OR "Odd""Name" == 'a''b') ORDER BY "Unit Price" DESC,id LIMIT 2 OFFSET 1`
	filter, err := parseCSVFilter(&models.CSVBinding{Kind: "database", Name: "catalog", Where: where})
	if err != nil {
		t.Fatal(err)
	}
	sql := filter.databaseSelection(newRequestMetadata(httptest.NewRequest("GET", "/?max=7%27%2C8", nil), "/"))
	if strings.Contains(sql.Clause, "7'") || !strings.Contains(sql.Clause, `"Odd""Name" = $5`) || !strings.HasSuffix(sql.Clause, ` ORDER BY "Unit Price" DESC,"id" LIMIT 2 OFFSET 1`) || !reflect.DeepEqual(sql.Args, []any{"1", "7',8", "2", nil, "a'b"}) {
		t.Fatal(sql)
	}
	if _, err := parseCSVFilter(&models.CSVBinding{Kind: "database", SourceProjectID: 8, Name: "catalog"}); err == nil {
		t.Fatal("cross-project reference accepted")
	}
}
