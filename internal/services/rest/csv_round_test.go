package rest

import (
	"testing"

	"SuperStub/internal/domain/models"
)

func TestNumericRound(t *testing.T) {
	checkNumericFunctions(t, []numericFilterCase{
		{"round(amount) = 6", "ac"},
		{"ROUND(amount, 1) = 5.8", "a"},
		{"ROUND(amount, +1) = -5.8", "b"},
		{"ROUND(amount, -1) = 10", "ac"},
		{"ROUND(amount, -1) = -10", "b"},
		{"ROUND(amount / units, 2) = 2.88", "a"},
		{"ROUND(amount / units, 2) IS NULL", "cde"},
		{"ABS(ROUND(amount,1)) = 5.8", "ab"},
		{"amount = ROUND(amount)", "c"},
		{"ROUND(amount * '{{request.query.divisor}}') = 7", "e"},
		{"ROUND(amount, 1) BETWEEN -5.8 AND 0.3", "bf"},
	})
}

func TestNumericRoundPrecision(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "amount\n-1.005\n1.005\n1.004999999999999999\n-15\n15\n2.5\n-2.5", ColumnTypes: models.CSVColumnTypes{"amount": {Type: "DECIMAL"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]string{
		"ROUND(amount, 2) = -1.01": "-1.005",
		"ROUND(amount, 2) = 1.01":  "1.005",
		"ROUND(amount, 2) = 1":     "1.004999999999999999",
		"ROUND(amount, -1) = -20":  "-15",
		"ROUND(amount, -1) = 20":   "15",
		"ROUND(amount) = 3":        "2.5",
		"ROUND(amount) = -3":       "-2.5",
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: q})
		if err != nil {
			t.Fatal(err)
		}
		if got := f.selectRows(table, requestMetadata{}).Rows; len(got) != 1 || got[0][0] != want {
			t.Fatal(q, got)
		}
	}
	for _, q := range []string{"ROUND()=1", "ROUND(amount,)=0", "ROUND(amount,1,2)=0", "ROUND(amount,0.5)=0", "ROUND(amount,19)=0", "ROUND(amount,-19)=0", "ROUND(amount,units)=0", "ROUND(amount,1+1)=0", "ROUND(amount,'{{request.query.places}}')=0", "ROUND(1.5)=2"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: q}); err == nil {
			t.Errorf("accepted %s", q)
		}
	}
}
