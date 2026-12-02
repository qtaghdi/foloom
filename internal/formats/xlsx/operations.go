package xlsx

import (
	"errors"
	"fmt"
	"strings"

	"github.com/xuri/excelize/v2"
)

func (s *Session) validateOperation(op Operation) error {
	if op.Pivot != nil && op.Type != "create_pivot" && op.Type != "configure_pivot" {
		return fmt.Errorf("pivot payload does not match operation")
	}
	if op.ImageBase64 != "" && op.Type != "add_image" {
		return fmt.Errorf("image payload does not match operation")
	}
	if (op.Chart != nil || op.ChartSeriesIndex != nil) && !isChartAuthoringOperation(op.Type) {
		return fmt.Errorf("chart payload does not match operation")
	}
	if op.Validation != nil && !isValidationOperation(op.Type) {
		return fmt.Errorf("%w: rule payload does not match the operation", ErrDataValidation)
	}
	if (op.Conditional != nil || op.RulePriority != nil) && !isConditionalOperation(op.Type) {
		return fmt.Errorf("%w: rule payload does not match the operation", ErrConditionalFormatting)
	}
	if op.TableSort != nil && op.Type != "sort_table" {
		return fmt.Errorf("sort payload does not match operation")
	}
	if (op.TableName != "" || op.TableAutoFilter != nil || op.TableFilter != nil) && op.Type != "create_table" && op.Type != "create_pivot" && !isTableFilterOperation(op.Type) && !isTableManagementOperation(op.Type) {
		return fmt.Errorf("table payload does not match operation")
	}
	if isWorksheetOperation(op.Type) {
		return s.validateWorksheetOperation(op)
	}
	if op.Type != "set_cell" && op.Type != "set_formula" && op.Type != "paste_range" && op.Type != "set_format" && op.Type != "merge_cells" && op.Type != "unmerge_cells" && !isStructuralOperation(op.Type) && !isObjectOperation(op.Type) && !isValidationOperation(op.Type) && !isConditionalOperation(op.Type) && op.Type != "create_table" && !isTableFilterOperation(op.Type) && !isTableManagementOperation(op.Type) && !isPivotOperation(op.Type) {
		return fmt.Errorf("unsupported type %q", op.Type)
	}
	if !s.hasSheet(op.Sheet) {
		return fmt.Errorf("unknown sheet %q", op.Sheet)
	}
	if isValidationOperation(op.Type) {
		if err := validateRuleOperation(op); err != nil {
			return err
		}
		if op.Validation != nil && op.Validation.hasReferencedBounds() {
			target, _ := validationRef(op.Range)
			_, err := s.resolveValidationNumericBounds(op.Sheet, target, *op.Validation, nil)
			return err
		}
		if op.Validation != nil && (op.Validation.SourceRange != "" || op.Validation.SourceName != "") {
			source, err := resolveRuleSource(op.Sheet, *op.Validation, namedValidationSources(s.file))
			if err != nil {
				return fmt.Errorf("%w: %v", ErrDataValidation, err)
			}
			target, _ := validationRef(op.Range)
			if source.sheet == op.Sheet && target.intersects(source.rect) {
				return fmt.Errorf("%w: dropdown source cannot intersect the validated range", ErrDataValidation)
			}
			if _, err := s.readRuleSource(source.sheet, source.rect, nil); err != nil {
				return fmt.Errorf("%w: %v", ErrDataValidation, err)
			}
		}
		return nil
	}
	if isConditionalOperation(op.Type) {
		return validateConditionalOperation(op)
	}
	if op.Type == "create_pivot" {
		if op.TableAutoFilter != nil || op.TableFilter != nil || (op.Range != "") == (op.TableName != "") {
			return fmt.Errorf("choose either one fixed source range or one native table")
		}
		if op.TableName != "" {
			return s.validatePivotTarget(op)
		}
		return s.validatePivot(op)
	}
	if op.Type == "configure_pivot" {
		if op.Range != "" || op.Cell != "" || op.Pivot == nil || op.Pivot.OutputSheet != "" {
			return fmt.Errorf("pivot configuration requires a report sheet and field assignments with its existing source")
		}
		return nil
	}
	if op.Type == "refresh_pivot" {
		if op.Range != "" || op.Cell != "" {
			return fmt.Errorf("pivot refresh only accepts a report sheet")
		}
		return nil
	}

	if isTableManagementOperation(op.Type) {
		return validateTableManagement(op)
	}
	if isTableFilterOperation(op.Type) {
		return validateTableFilter(op)
	}
	if op.Type == "create_table" {
		return s.validateTableCreation(op)
	}
	if isStructuralOperation(op.Type) {
		if op.Index < 1 {
			return errors.New("structural operation index must be at least 1")
		}
		if op.Count < 1 || op.Count > 1_000 {
			return errors.New("structural operation count must be between 1 and 1000")
		}
		limit := 1_048_576
		if op.Type == "insert_columns" || op.Type == "delete_columns" {
			limit = 16_384
		}
		if op.Index+op.Count-1 > limit {
			return fmt.Errorf("structural operation exceeds worksheet limit %d", limit)
		}
		return nil
	}
	if op.Type == "add_image" {
		cell := strings.ToUpper(op.Cell)
		if _, _, err := excelize.CellNameToCoordinates(cell); err != nil {
			return fmt.Errorf("invalid image anchor cell %q", op.Cell)
		}
		pictures, err := s.file.GetPictures(op.Sheet, cell)
		if err != nil {
			return err
		}
		if len(pictures) > 0 {
			return fmt.Errorf("the image anchor cell already contains a picture")
		}
		return nil
	}
	if isChartAuthoringOperation(op.Type) {
		return s.validateChartEditing(op)
	}
	if isObjectOperation(op.Type) {
		return s.validateObjectOperationLocked(op)
	}
	if op.Type == "paste_range" {
		_, _, width, height, err := parseRange(op.Range)
		if err != nil {
			return err
		}
		if len(op.Cells) != height {
			return fmt.Errorf("paste range requires %d rows, got %d", height, len(op.Cells))
		}
		for row, cells := range op.Cells {
			if len(cells) != width {
				return fmt.Errorf("paste row %d requires %d cells, got %d", row, width, len(cells))
			}
		}
		return nil
	}
	if op.Type == "set_format" {
		if op.Format == nil {
			return errors.New("format is required")
		}
		_, _, _, _, err := parseRange(op.Range)
		return err
	}
	if op.Type == "merge_cells" || op.Type == "unmerge_cells" {
		_, _, width, height, err := parseRange(op.Range)
		if err != nil {
			return err
		}
		if op.Type == "merge_cells" && width == 1 && height == 1 {
			return errors.New("merge range must contain more than one cell")
		}
		return nil
	}
	if _, _, err := excelize.CellNameToCoordinates(op.Cell); err != nil {
		return fmt.Errorf("invalid cell %q", op.Cell)
	}
	if op.Type == "set_formula" && op.Formula == "" {
		return errors.New("formula is required")
	}
	return nil
}

func isObjectOperation(operationType string) bool {
	switch operationType {
	case "add_chart", "set_chart_series", "add_image", "set_image", "delete_image", "set_chart", "delete_chart":
		return true
	default:
		return false
	}
}

func isStructuralOperation(operationType string) bool {
	switch operationType {
	case "insert_rows", "delete_rows", "insert_columns", "delete_columns":
		return true
	default:
		return false
	}
}

func (s *Session) applyStructuralOperationLocked(op Operation) error {
	var err error
	switch op.Type {
	case "insert_rows":
		err = s.file.InsertRows(op.Sheet, op.Index, op.Count)
	case "delete_rows":
		for range op.Count {
			if err = s.file.RemoveRow(op.Sheet, op.Index); err != nil {
				break
			}
		}
	case "insert_columns":
		column, columnErr := excelize.ColumnNumberToName(op.Index)
		if columnErr != nil {
			return fmt.Errorf("resolve column %d: %w", op.Index, columnErr)
		}
		err = s.file.InsertCols(op.Sheet, column, op.Count)
	case "delete_columns":
		column, columnErr := excelize.ColumnNumberToName(op.Index)
		if columnErr != nil {
			return fmt.Errorf("resolve column %d: %w", op.Index, columnErr)
		}
		for range op.Count {
			if err = s.file.RemoveCol(op.Sheet, column); err != nil {
				break
			}
		}
	}
	if err != nil {
		return fmt.Errorf("apply %s at %s index %d: %w", op.Type, op.Sheet, op.Index, err)
	}
	return nil
}

func (s *Session) applyFormatLocked(op Operation) error {
	startCol, startRow, width, height, _ := parseRange(op.Range)
	for row := startRow; row < startRow+height; row++ {
		for col := startCol; col < startCol+width; col++ {
			cell, _ := excelize.CoordinatesToCellName(col, row)
			styleID, err := s.file.GetCellStyle(op.Sheet, cell)
			if err != nil {
				return fmt.Errorf("read style %s!%s: %w", op.Sheet, cell, err)
			}
			style, err := s.file.GetStyle(styleID)
			if err != nil {
				return fmt.Errorf("read style definition %s!%s: %w", op.Sheet, cell, err)
			}
			if style.Font == nil {
				style.Font = &excelize.Font{}
			}
			format := op.Format
			if format.Bold != nil {
				style.Font.Bold = *format.Bold
			}
			if format.Italic != nil {
				style.Font.Italic = *format.Italic
			}
			if format.FontFamily != nil {
				style.Font.Family = *format.FontFamily
			}
			if format.FontSize != nil {
				style.Font.Size = *format.FontSize
			}
			if format.FontColor != nil {
				style.Font.Color = excelColor(*format.FontColor)
			}
			if format.FillColor != nil {
				if *format.FillColor == "" {
					style.Fill = excelize.Fill{}
				} else {
					style.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{excelColor(*format.FillColor)}}
				}
			}
			if format.NumberFormat != nil {
				if *format.NumberFormat == "" {
					style.CustomNumFmt = nil
					style.NumFmt = 0
				} else {
					style.CustomNumFmt = format.NumberFormat
				}
			}
			newStyleID, err := s.file.NewStyle(style)
			if err != nil {
				return fmt.Errorf("create style for %s!%s: %w", op.Sheet, cell, err)
			}
			if err := s.file.SetCellStyle(op.Sheet, cell, cell, newStyleID); err != nil {
				return fmt.Errorf("set style %s!%s: %w", op.Sheet, cell, err)
			}
		}
	}
	return nil
}

func (s *Session) operationChanges(op Operation) ([]CellChange, error) {
	if op.Type != "paste_range" {
		return []CellChange{{Cell: strings.ToUpper(op.Cell), Value: op.Value, Formula: op.Formula}}, nil
	}
	startCol, startRow, _, _, err := parseRange(op.Range)
	if err != nil {
		return nil, err
	}
	changes := make([]CellChange, 0, len(op.Cells)*len(op.Cells[0]))
	for rowOffset, row := range op.Cells {
		for colOffset, cell := range row {
			address, _ := excelize.CoordinatesToCellName(startCol+colOffset, startRow+rowOffset)
			changes = append(changes, CellChange{Cell: address, Value: cell.Value, Formula: cell.Formula})
		}
	}
	return changes, nil
}

func parseRange(ref string) (startCol, startRow, width, height int, err error) {
	parts := strings.Split(strings.ToUpper(strings.TrimSpace(ref)), ":")
	if len(parts) == 1 {
		parts = append(parts, parts[0])
	}
	if len(parts) != 2 {
		return 0, 0, 0, 0, fmt.Errorf("invalid range %q", ref)
	}
	startCol, startRow, err = excelize.CellNameToCoordinates(parts[0])
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("invalid range %q", ref)
	}
	endCol, endRow, coordErr := excelize.CellNameToCoordinates(parts[1])
	if coordErr != nil || startCol > endCol || startRow > endRow {
		return 0, 0, 0, 0, fmt.Errorf("invalid range %q", ref)
	}
	width = endCol - startCol + 1
	height = endRow - startRow + 1
	if width*height > maxRangeCells {
		return 0, 0, 0, 0, fmt.Errorf("range exceeds %d cells", maxRangeCells)
	}
	return startCol, startRow, width, height, nil
}

func normalizeFormula(formula string) string {
	return strings.TrimPrefix(formula, "=")
}

func changeText(change CellChange) string {
	if change.Formula != "" {
		return change.Formula
	}
	if change.Value == nil {
		return ""
	}
	return fmt.Sprint(change.Value)
}

func excelColor(value string) string {
	return strings.ToUpper(strings.TrimPrefix(value, "#"))
}
