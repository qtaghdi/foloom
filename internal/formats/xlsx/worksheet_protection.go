package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"path"
	"strings"

	"github.com/xuri/excelize/v2"
)

type protectedSheet struct {
	cellsProtected   bool
	objectsProtected bool
	unlocked         map[string]bool
	merged           []protectedMerge
}

type protectedMerge struct {
	firstColumn, firstRow, lastColumn, lastRow int
}

const worksheetProtectionWarning = "protected worksheets accept value and formula changes only in explicitly unlocked, unmerged cells; unsupported protection settings and structure changes remain restricted"

func appendProtectionWarning(warnings []FeatureWarning, protections map[string]protectedSheet) []FeatureWarning {
	if len(protections) == 0 {
		return warnings
	}
	return append(warnings, FeatureWarning{Feature: "worksheet protection", Message: worksheetProtectionWarning})
}

func captureWorksheetProtections(content []byte) (map[string]protectedSheet, error) {
	worksheets, err := worksheetParts(content)
	if err != nil {
		return nil, err
	}
	return inspectWorksheetProtections(content, worksheets)
}

func inspectWorksheetProtections(content []byte, worksheets map[string][]byte) (map[string]protectedSheet, error) {
	hasProtection := false
	for _, worksheet := range worksheets {
		if bytes.Contains(worksheet, []byte("sheetProtection")) {
			hasProtection = true
			break
		}
	}
	if !hasProtection {
		return nil, nil
	}
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, err
	}
	parts := make(map[string]*zip.File, len(archive.File))
	for _, file := range archive.File {
		parts[path.Clean(file.Name)] = file
	}
	workbook, err := readPackageXML[workbookPackage](parts, "xl/workbook.xml")
	if err != nil {
		return nil, err
	}
	rels, err := readPackageXML[packageRelationships](parts, "xl/_rels/workbook.xml.rels")
	if err != nil {
		return nil, err
	}
	stylesPart := "xl/styles.xml"
	for _, rel := range rels.Items {
		if strings.HasSuffix(rel.Type, "/styles") {
			stylesPart = resolvePackageTarget("xl/workbook.xml", rel.Target)
			break
		}
	}
	styles, err := readPackageXML[struct {
		CellStyles []struct {
			Apply      string `xml:"applyProtection,attr"`
			Protection *struct {
				Locked string `xml:"locked,attr"`
			} `xml:"protection"`
		} `xml:"cellXfs>xf"`
	}](parts, stylesPart)
	if err != nil {
		return nil, err
	}
	unlockedStyles := make(map[int]bool)
	for index, style := range styles.CellStyles {
		if (style.Apply == "true" || style.Apply == "1") && style.Protection != nil &&
			(style.Protection.Locked == "false" || style.Protection.Locked == "0") {
			unlockedStyles[index] = true
		}
	}

	result := make(map[string]protectedSheet)
	for _, item := range workbook.Sheets {
		part := resolvePackageTarget("xl/workbook.xml", relationshipTarget(rels, item.RID))
		worksheet := worksheets[part]
		if !bytes.Contains(worksheet, []byte("sheetProtection")) {
			continue
		}
		protection, err := readWorksheetProtection(worksheet, unlockedStyles)
		if err != nil {
			return nil, fmt.Errorf("inspect worksheet protection for %s: %w", item.Name, err)
		}
		if protection.cellsProtected || protection.objectsProtected {
			result[item.Name] = protection
		}
	}
	return result, nil
}

func readWorksheetProtection(content []byte, unlockedStyles map[int]bool) (protectedSheet, error) {
	var sheet struct {
		Protection *struct {
			Sheet   string `xml:"sheet,attr"`
			Objects string `xml:"objects,attr"`
		} `xml:"sheetProtection"`
		Rows []struct {
			Cells []struct {
				Address string `xml:"r,attr"`
				Style   *int   `xml:"s,attr"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
		Merges []struct {
			Reference string `xml:"ref,attr"`
		} `xml:"mergeCells>mergeCell"`
	}
	if err := xml.Unmarshal(content, &sheet); err != nil {
		return protectedSheet{}, err
	}
	if sheet.Protection == nil {
		return protectedSheet{}, nil
	}
	enabled := func(value string) bool { return value != "" && value != "false" && value != "0" }
	protection := protectedSheet{
		cellsProtected:   enabled(sheet.Protection.Sheet),
		objectsProtected: enabled(sheet.Protection.Objects),
		unlocked:         make(map[string]bool),
	}
	if !protection.cellsProtected {
		return protection, nil
	}
	for _, row := range sheet.Rows {
		for _, cell := range row.Cells {
			if cell.Style != nil && unlockedStyles[*cell.Style] {
				protection.unlocked[strings.ToUpper(cell.Address)] = true
			}
		}
	}
	for _, cellRange := range sheet.Merges {
		start, end, ok := strings.Cut(cellRange.Reference, ":")
		if !ok {
			end = start
		}
		firstColumn, firstRow, firstErr := excelize.CellNameToCoordinates(start)
		lastColumn, lastRow, lastErr := excelize.CellNameToCoordinates(end)
		if firstErr != nil || lastErr != nil || firstColumn > lastColumn || firstRow > lastRow {
			// The anchor may differ from the address supplied by the caller.
			// Without reliable coordinates no address on this sheet is safe to write.
			clear(protection.unlocked)
			break
		}
		protection.merged = append(protection.merged, protectedMerge{firstColumn, firstRow, lastColumn, lastRow})
	}
	return protection, nil
}

func (s *Session) validateProtection(op Operation) error {
	protection, exists := s.protections[op.Sheet]
	if !exists || op.Type == "add_sheet" {
		return nil
	}
	if !protection.cellsProtected {
		if protection.objectsProtected && (isObjectOperation(op.Type) || isWorksheetOperation(op.Type)) {
			return fmt.Errorf("operation %s is restricted on protected worksheet %q", op.Type, op.Sheet)
		}
		return nil
	}
	switch op.Type {
	case "set_cell", "set_formula", "paste_range":
		changes, err := s.operationChanges(op)
		if err != nil {
			return err
		}
		for _, change := range changes {
			if !protection.allowsCell(change.Cell) {
				return fmt.Errorf("cell %s!%s is locked or has unsupported worksheet protection", op.Sheet, change.Cell)
			}
		}
		return nil
	default:
		return fmt.Errorf("operation %s is restricted on protected worksheet %q", op.Type, op.Sheet)
	}
}

func (p protectedSheet) allowsCell(address string) bool {
	address = strings.ReplaceAll(address, "$", "")
	if !p.unlocked[address] {
		return false
	}
	column, row, err := excelize.CellNameToCoordinates(address)
	if err != nil {
		return false
	}
	for _, merge := range p.merged {
		if merge.firstColumn <= column && column <= merge.lastColumn && merge.firstRow <= row && row <= merge.lastRow {
			return false
		}
	}
	return true
}
