package xlsx

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

type validationNumericOperand struct {
	number *float64
	cell   string
}

type validationNumericBounds struct {
	first  validationNumericOperand
	second validationNumericOperand
}

// Imported rules can use a fixed cell on the same sheet as a numeric bound.
// Keep these rules in their native form and resolve only stored numbers.
func parseValidationNumericBounds(kind, operator, first, second string, allowBlank bool) (*ValidationRule, *validationNumericBounds) {
	if kind != "whole" && kind != "decimal" {
		return nil, nil
	}
	firstNumber, firstCell := conditionalOperand(first)
	if !validConditionalOperand(firstNumber, firstCell) {
		return nil, nil
	}
	bounds := validationNumericBounds{first: validationNumericOperand{number: firstNumber, cell: firstCell}}
	switch operator {
	case "", "between", "notBetween":
		if operator == "" {
			operator = "between"
		}
		number, cell := conditionalOperand(second)
		if !validConditionalOperand(number, cell) {
			return nil, nil
		}
		bounds.second = validationNumericOperand{number: number, cell: cell}
	case "equal", "notEqual", "greaterThan", "greaterThanOrEqual", "lessThan", "lessThanOrEqual":
		// Calc can emit a zero as the unused second operand.
		if second != "" && second != "0" {
			return nil, nil
		}
	default:
		return nil, nil
	}
	if bounds.first.cell == "" && bounds.second.cell == "" {
		return nil, nil
	}
	return &ValidationRule{Type: kind, Operator: operator, AllowBlank: allowBlank}, &bounds
}

func (s *Session) resolveValidationNumericBounds(sheet string, entry applicableValidation, changes map[string]CellChange) (ValidationRule, error) {
	rule := entry.rule
	var err error
	rule.Minimum, err = s.readValidationNumericOperand(sheet, entry.rectangle, entry.fixedBounds.first, changes)
	if err != nil {
		return ValidationRule{}, err
	}
	rule.Maximum, err = s.readValidationNumericOperand(sheet, entry.rectangle, entry.fixedBounds.second, changes)
	if err != nil {
		return ValidationRule{}, err
	}
	if rule.Maximum != nil && *rule.Maximum < *rule.Minimum {
		return ValidationRule{}, fmt.Errorf("%w: saved numeric rule on %s has reversed bounds", ErrDataValidation, sheet)
	}
	return rule, nil
}

func (s *Session) readValidationNumericOperand(sheet string, target validationRect, operand validationNumericOperand, changes map[string]CellChange) (*float64, error) {
	if operand.cell == "" {
		return operand.number, nil
	}
	address := strings.ReplaceAll(operand.cell, "$", "")
	source, _ := validationRef(address)
	if target.intersects(source) {
		return nil, fmt.Errorf("%w: numeric validation source %s!%s overlaps its target range", ErrDataValidation, sheet, address)
	}
	var raw string
	if change, changed := changes[address]; changed {
		if change.Formula == "" {
			switch value := change.Value.(type) {
			case float32, float64, int, int64:
				raw = fmt.Sprint(value)
			}
		}
	} else {
		kind, err := s.file.GetCellType(sheet, address)
		if err != nil {
			return nil, err
		}
		formula, err := s.file.GetCellFormula(sheet, address)
		if err != nil {
			return nil, err
		}
		if formula == "" && (kind == excelize.CellTypeNumber || kind == excelize.CellTypeUnset) {
			raw, err = s.file.GetCellValue(sheet, address, excelize.Options{RawCellValue: true})
			if err != nil {
				return nil, err
			}
		}
	}
	number, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return nil, fmt.Errorf("%w: numeric validation source %s!%s must contain a finite stored number", ErrDataValidation, sheet, address)
	}
	return &number, nil
}
