package rest

import (
	"errors"
	"regexp"
	"strings"

	"SuperStub/internal/domain/models"
)

// Only the names in this grammar can become SQL function calls.
var csvTextCall = regexp.MustCompile(`(?i)^(LOWER|UPPER|TRIM|LTRIM|RTRIM|SUBSTRING)\s*\(`)
var csvTextColumn = regexp.MustCompile(`(?i)^` + csvIdentifier)

type csvTextOp struct {
	name      string
	trimChar  string
	substring *csvSubstring
}

type csvTextOps []csvTextOp

func (ops csvTextOps) apply(value string) string {
	for i := len(ops) - 1; i >= 0; i-- {
		char := ops[i].trimChar
		if char == "" {
			char = " "
		}
		switch ops[i].name {
		case "SUBSTRING":
			value = ops[i].substring.apply(value)
		case "LOWER":
			value = strings.ToLower(value)
		case "UPPER":
			value = strings.ToUpper(value)
		case "TRIM":
			value = strings.Trim(value, char)
		case "LTRIM":
			value = strings.TrimLeft(value, char)
		case "RTRIM":
			value = strings.TrimRight(value, char)
		}
	}
	return value
}

func (ops csvTextOps) cell(table models.CSVTable, column int, row []string) models.CSVValue {
	cell := table.Cell(column, row[column])
	if len(ops) == 0 || cell.Null() {
		return cell
	}
	// The binding checks the column type before processing any rows.
	result, _ := table.Operand(column, ops.apply(cell.Text()))
	return result
}

func (ops csvTextOps) write(sql *strings.Builder, driver string, operand func(csvPredicate), writeArg func()) {
	for _, op := range ops {
		if op.trimChar != "" {
			op.openTrim(sql, driver, operand)
			continue
		}
		if op.substring != nil {
			op.substring.open(sql, driver)
			continue
		}
		sql.WriteString(op.name)
		sql.WriteByte('(')
	}
	writeArg()
	for i := len(ops) - 1; i >= 0; i-- {
		if sub := ops[i].substring; sub != nil {
			sub.close(sql, driver)
			continue
		}
		sql.WriteByte(')')
	}
}

// BETWEEN expands to two comparisons and NOT wraps its operand.
func (p *csvPredicate) setColumnText(text *csvString) error {
	if p.left != nil {
		if err := p.left.setColumnText(text); err != nil {
			return err
		}
		if p.right != nil {
			return p.right.setColumnText(text)
		}
		return nil
	}
	if p.arithmetic != nil {
		return errors.New("cannot compare text with an arithmetic expression")
	}
	p.columnText = text
	return nil
}

func (p csvPredicate) usesText() bool {
	if p.columnText != nil || p.valueText != nil {
		return true
	}
	for i := range p.list {
		if p.list[i].valueText != nil {
			return true
		}
	}
	return false
}
