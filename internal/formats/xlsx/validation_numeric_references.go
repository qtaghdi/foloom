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
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return nil, fmt.Errorf("%w: numeric validation source %s!%s must contain a finite stored number", ErrDataValidation, sheet, address)
	}
	return &value, nil
}
