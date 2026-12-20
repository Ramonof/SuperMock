package rest

import (
	"SuperStub/internal/domain/models"
	"testing"
)

func TestCSVOriginalHeadersAndLegacyKeys(t *testing.T) {
	const csv = "id,First Name,Active,Price,\"He said \"\"Hi\"\"\"\na,Ada,true,3,x\nb,Tom,false,2,y"
	table, err := (models.CSVSourceData{Contents: csv, ColumnTypes: models.CSVColumnTypes{"Active": {Type: "BOOLEAN"}, "price": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for where, want := range map[string]string{
		`"First Name" IN ('Ada','Ray')`:                            "a",
		`"first name" = 'Tom'`:                                     "b",
		`"FIRST NAME" IS NOT NULL`:                                 "",
		`"Active" IS TRUE`:                                         "a",
		`PrIcE > 1 ORDER BY "Price" + 1`:                           "ba",
		`"He said ""Hi""" LIKE 'x%'`:                               "a",
		`POSITION('o' IN "First Name") = 2`:                        "b",
		`"Price" IN ("Price",1) ORDER BY LOWER("First Name") DESC`: "ba",
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "events", Where: where})
		if err != nil {
			t.Fatal(where, err)
		}
		var got string
		for _, row := range f.selectRows(table, requestMetadata{}).Rows {
			got += row[0]
		}
		if got != want {
			t.Errorf("%s got %q want %q", where, got, want)
		}
	}
	for _, name := range []string{"First Name", "first name"} {
		got, err := csvTemplateValue(table, templatePart{field: "csvCell", key: name}, 100)
		if err != nil || got != "Ada" {
			t.Fatal(got, err)
		}
	}
	if _, err := (models.CSVSourceData{Contents: csv, ColumnTypes: models.CSVColumnTypes{"Price": {Type: "STRING"}, "price": {Type: "INTEGER"}}}).Table(); err == nil {
		t.Fatal("duplicate type declaration accepted")
	}
}
