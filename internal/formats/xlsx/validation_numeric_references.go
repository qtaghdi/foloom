package xlsx

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

func (r ValidationRule) hasReferencedBounds() bool {
	return r.MinimumCell != "" || r.MaximumCell != ""
}

func numericValidationFormula(number *float64, cell string) string {
	if number != nil {
		return strconv.FormatFloat(*number, 'g', -1, 64)
	}
	return canonicalConditionalCell(cell)
}

// Use the scalar types that the cell writer actually stores as numbers.
// Numeric-looking strings must still be stored and evaluated as text.
func validationNumberInput(value any) (float64, bool) {
	switch value.(type) {
	case float32, float64, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return parseValidationNumber(fmt.Sprint(value))
	default:
		return 0, false
	}
}

func parseValidationNumber(raw string) (float64, bool) {
	number, err := strconv.ParseFloat(raw, 64)
	return number, err == nil && !math.IsNaN(number) && !math.IsInf(number, 0)
}

// Resolve references from stored numbers and the final pending cell values.
// Formula values and a rule pointing into its own target stay unsupported.
func (s *Session) resolveValidationNumericBounds(sheet string, target validationRect, rule ValidationRule, changes map[string]CellChange) (ValidationRule, error) {
	var err error
	rule.Minimum, err = s.readValidationNumericOperand(sheet, target, rule.Minimum, rule.MinimumCell, changes)
	if err != nil {
		return ValidationRule{}, err
	}
	rule.Maximum, err = s.readValidationNumericOperand(sheet, target, rule.Maximum, rule.MaximumCell, changes)
	if err != nil {
		return ValidationRule{}, err
	}
	if rule.Maximum != nil && *rule.Maximum < *rule.Minimum {
		return ValidationRule{}, fmt.Errorf("%w: saved numeric rule on %s has reversed bounds", ErrDataValidation, sheet)
	}
	rule.MinimumCell, rule.MaximumCell = "", ""
	return rule, nil
}

func (s *Session) readValidationNumericOperand(sheet string, target validationRect, number *float64, cell string, changes map[string]CellChange) (*float64, error) {
	if cell == "" {
		return number, nil
	}
	address := strings.ReplaceAll(canonicalConditionalCell(cell), "$", "")
	source, _ := validationRef(address)
	if target.intersects(source) {
		return nil, fmt.Errorf("%w: numeric validation source %s!%s overlaps its target range", ErrDataValidation, sheet, address)
	}
	var raw string
	if change, changed := changes[address]; changed {
		if change.Formula == "" {
			if value, ok := validationNumberInput(change.Value); ok {
				return &value, nil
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
	value, valid := parseValidationNumber(raw)
	if !valid {
		return nil, fmt.Errorf("%w: numeric validation source %s!%s must contain a finite stored number", ErrDataValidation, sheet, address)
	}
	return &value, nil
}
