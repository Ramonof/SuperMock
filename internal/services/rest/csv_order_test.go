package rest

import (
	"SuperStub/internal/domain/models"
	"strings"
	"testing"
)

func TestCSVMultiColumnOrderAndPagination(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "id,area,\"order,qty\"\na,x,2\nb,y,3\nc,x,10\nd,x,2\ne,y,\n", ColumnTypes: models.CSVColumnTypes{"order,qty": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ where, want string }{
		{`ORDER BY area, "order,qty" DESC`, "cadeb"},
		{`ORDER BY area DESC, "order,qty" ASC, id DESC`, "bedac"},
		{`area = 'x' ORDER BY "order,qty" DESC, id DESC LIMIT 1 OFFSET 1`, "d"},
		{"ORDER BY area, missing", ""},
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "catalog", Where: tc.where})
		if err != nil {
			t.Fatal(err)
		}
		var got string
		for _, row := range f.selectRows(table, requestMetadata{}).Rows {
			got += row[0]
		}
		if got != tc.want {
			t.Errorf("%s: %s want %s", tc.where, got, tc.want)
		}
	}
	for _, q := range []string{"ORDER BY area,", "ORDER BY area,,id", "ORDER BY area id", "ORDER BY area DESCENDING", "ORDER BY " + strings.Repeat("id,", 128) + "area"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "catalog", Where: q}); err == nil {
			t.Errorf("accepted %.60q", q)
		}
	}
}
