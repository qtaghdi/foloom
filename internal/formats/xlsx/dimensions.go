package xlsx

import (
	"fmt"
	"strings"

	"github.com/xuri/excelize/v2"
)

func inspectSheetDimensions(file *excelize.File) (map[string]SheetDimensions, error) {
	result := make(map[string]SheetDimensions)
	names := namedValidationSources(file)
	for _, sheet := range file.GetSheetList() {
		dimensions := SheetDimensions{Name: sheet}
		rows, err := file.Rows(sheet)
		if err != nil {
			return nil, fmt.Errorf("inspect rows for %s: %w", sheet, err)
		}
		for rows.Next() {
			dimensions.Rows++
			columns, columnsErr := rows.Columns(excelize.Options{RawCellValue: true})
			if columnsErr != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("inspect columns for %s: %w", sheet, columnsErr)
			}
			if len(columns) > dimensions.Columns {
				dimensions.Columns = len(columns)
			}
		}
		if err := rows.Error(); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("iterate rows for %s: %w", sheet, err)
		}
		if err := rows.Close(); err != nil {
			return nil, fmt.Errorf("close row reader for %s: %w", sheet, err)
		}

		if ref, err := file.GetSheetDimension(sheet); err == nil && ref != "" {
			growDimensionsFromRange(&dimensions, ref)
		}
		tables, err := file.GetTables(sheet)
		if err != nil {
			return nil, fmt.Errorf("inspect tables for %s: %w", sheet, err)
		}
		for _, table := range tables {
			growDimensionsFromRange(&dimensions, table.Range)
		}
		merges, err := file.GetMergeCells(sheet, true)
		if err != nil {
			return nil, fmt.Errorf("inspect merged cells for %s: %w", sheet, err)
		}
		for _, merge := range merges {
			growDimensionsFromRange(&dimensions, merge[0])
		}
		growDimensionsFromReferencedValidation(file, &dimensions, names)
		result[sheet] = dimensions
	}
	return result, nil
}

// An imported list may cover an empty input area outside the stored cells.
func growDimensionsFromReferencedValidation(file *excelize.File, dimensions *SheetDimensions, names map[string]namedValidationSource) {
	rules, err := file.GetDataValidations(dimensions.Name)
	if err != nil {
		return
	}
	for _, item := range rules {
		rule := parseSupportedValidation(item.Type, item.Operator, item.Formula1, item.Formula2, item.AllowBlank)
		if rule == nil || (rule.SourceName == "" && rule.SourceRange == "") {
			continue
		}
		source, err := resolveRuleSource(dimensions.Name, *rule, names)
		if err != nil {
			continue
		}
		for _, ref := range strings.Fields(item.Sqref) {
			rect, err := validationRef(ref)
			if err == nil && (source.sheet != dimensions.Name || !source.rect.intersects(rect)) &&
				(rect.c2-rect.c1+1)*(rect.r2-rect.r1+1) <= maxRangeCells {
				growDimensionsFromRange(dimensions, canonicalValidationRef(rect))
			}
		}
	}
}

func growDimensionsFromRange(dimensions *SheetDimensions, ref string) {
	parts := strings.Split(strings.ToUpper(strings.TrimSpace(ref)), ":")
	end := parts[len(parts)-1]
	column, row, err := excelize.CellNameToCoordinates(end)
	if err != nil {
		return
	}
	if row > dimensions.Rows {
		dimensions.Rows = row
	}
	if column > dimensions.Columns {
		dimensions.Columns = column
	}
}

func (s *Session) sheetDimensionsLocked() []SheetDimensions {
	result := make([]SheetDimensions, 0, len(s.dimensions))
	for _, sheet := range s.file.GetSheetList() {
		dimensions := s.dimensions[sheet]
		dimensions.Name = sheet
		result = append(result, dimensions)
	}
	return result
}

func (s *Session) growDimensionsLocked(operations []Operation) {
	for _, operation := range operations {
		dimensions := s.dimensions[operation.Sheet]
		dimensions.Name = operation.Sheet
		ref := operation.Cell
		if operation.Range != "" {
			ref = operation.Range
		}
		growDimensionsFromRange(&dimensions, ref)
		s.dimensions[operation.Sheet] = dimensions
	}
}
