package rest

import (
	"errors"
	"regexp"
	"strings"

	"SuperStub/internal/domain/models"
)

// Only the names in this grammar can become SQL function calls.
var csvTextCall = regexp.MustCompile(`(?i)^(LOWER|UPPER|TRIM|LTRIM|RTRIM)\s*\(`)
var csvTextColumn = regexp.MustCompile(`(?i)^` + csvIdentifier)

type csvTextOps []string

func (p *csvPredicateParser) textCalls(depth int) (csvTextOps, error) {
	var ops csvTextOps
	for {
		m := csvTextCall.FindStringSubmatch(p.rest)
		if m == nil {
			return ops, nil
		}
		p.nodes++
		if p.nodes > 256 || depth+len(ops) >= 64 {
			return nil, errors.New("text expression too complex")
		}
		ops = append(ops, strings.ToUpper(m[1]))
		p.advance(len(m[0]))
	}
}

func (p *csvPredicateParser) closeCalls(ops csvTextOps) error {
	for range ops {
		if !strings.HasPrefix(p.rest, ")") {
			return errors.New("expected one argument to a text function")
		}
		p.advance(1)
	}
	return nil
}

func (p *csvPredicateParser) textValue(column, op string, allowColumn bool, depth int) (*csvPredicate, error) {
	ops, err := p.textCalls(depth)
	if err != nil {
		return nil, err
	}
	value, err := p.simpleOperand(column, op)
	if err != nil {
		return nil, err
	}
	if value == nil && allowColumn {
		col := csvTextColumn.FindString(p.rest)
		if col != "" {
			value = &csvPredicate{column: column, op: op, rhs: &csvArithmetic{column: csvColumn(col)}}
			p.advance(len(col))
		}
	}
	if value == nil {
		return nil, errors.New("expected a text operand")
	}
	if err = p.closeCalls(ops); err != nil {
		return nil, err
	}
	value.valueOps = ops
	return value, nil
}

func (ops csvTextOps) apply(value string) string {
	for i := len(ops) - 1; i >= 0; i-- {
		switch ops[i] {
		case "LOWER":
			value = strings.ToLower(value)
		case "UPPER":
			value = strings.ToUpper(value)
		case "TRIM":
			value = strings.Trim(value, " ")
		case "LTRIM":
			value = strings.TrimLeft(value, " ")
		case "RTRIM":
			value = strings.TrimRight(value, " ")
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

func (ops csvTextOps) write(sql *strings.Builder, writeArg func()) {
	for _, op := range ops {
		sql.WriteString(op)
		sql.WriteByte('(')
	}
	writeArg()
	for range ops {
		sql.WriteByte(')')
	}
}

// BETWEEN expands to two comparisons and NOT wraps its operand.
func (p *csvPredicate) setColumnOps(ops csvTextOps) error {
	if p.left != nil {
		if err := p.left.setColumnOps(ops); err != nil {
			return err
		}
		if p.right != nil {
			return p.right.setColumnOps(ops)
		}
		return nil
	}
	if p.arithmetic != nil {
		return errors.New("cannot compare text with an arithmetic expression")
	}
	p.columnOps = ops
	return nil
}
func (p csvPredicate) usesText() bool {
	if len(p.columnOps)+len(p.valueOps) > 0 {
		return true
	}
	for i := range p.list {
		if len(p.list[i].valueOps) > 0 {
			return true
		}
	}
	return false
}
