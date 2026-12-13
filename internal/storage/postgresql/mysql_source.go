package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"SuperStub/internal/dbsource"
)

// Obtain names and native types directly from the relation, including views.
// In the same read-only transaction the metadata lock covers both SELECTs.
func queryMySQLRows(ctx context.Context, tx *sql.Tx, table string, selection dbsource.Selection) (*sql.Rows, error) {
	meta, err := tx.QueryContext(ctx, "SELECT * FROM "+table+" LIMIT 0")
	if err != nil {
		return nil, err
	}
	cols, err := meta.ColumnTypes()
	closeErr := meta.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if len(cols) == 0 || len(cols) > 128 {
		return nil, errors.New("database source requires 1 to 128 columns")
	}
	fields := make([]string, 0, len(cols))
	args := make([]any, 0, len(cols)+len(selection.Args))
	for _, column := range cols {
		value := "t." + dbsource.QuoteIdentifier("mysql", column.Name())
		switch column.DatabaseTypeName() {
		case "BINARY", "VARBINARY", "TINYBLOB", "BLOB", "MEDIUMBLOB", "LONGBLOB":
			value = "REPLACE(TO_BASE64(" + value + "),CHAR(10),'')"
		case "BIT":
			value = "CAST(" + value + " AS UNSIGNED)"
		case "GEOMETRY":
			value = "CAST(ST_AsGeoJSON(" + value + ") AS JSON)"
		}
		fields = append(fields, "CAST(? AS CHAR CHARACTER SET utf8mb4),"+value)
		args = append(args, column.Name())
	}
	query := "SELECT CASE WHEN OCTET_LENGTH(j)<=2097152 THEN j END FROM (SELECT CAST(JSON_OBJECT(" + strings.Join(fields, ",") + ") AS CHAR CHARACTER SET utf8mb4) AS j FROM " + table + " AS t" + selection.Clause + ") AS selected"
	return tx.QueryContext(ctx, query, append(args, selection.Args...)...)
}
