package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"path"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

func isWorksheetOperation(kind string) bool {
	switch kind {
	case "add_sheet", "rename_sheet", "delete_sheet":
		return true
	default:
		return false
	}
}

func (s *Session) validateWorksheetOperation(op Operation) error {
	if op.Type != "add_sheet" && !s.hasSheet(op.Sheet) {
		return fmt.Errorf("unknown sheet %q", op.Sheet)
	}
	if op.Type == "delete_sheet" {
		for _, sheet := range s.file.GetSheetList() {
			if sheet == op.Sheet {
				continue
			}
			visible, err := s.file.GetSheetVisible(sheet)
			if err != nil {
				return err
			}
			if visible {
				return nil
			}
		}
		return fmt.Errorf("the last visible worksheet cannot be deleted")
	}
	name := op.Sheet
	if op.Type == "rename_sheet" {
		name = op.NewName
	}
	if strings.TrimSpace(name) == "" || len(utf16.Encode([]rune(name))) > 31 ||
		strings.ContainsAny(name, `:\/?*[]`) || strings.ContainsFunc(name, unicode.IsControl) ||
		strings.HasPrefix(name, "'") || strings.HasSuffix(name, "'") || strings.EqualFold(name, "History") {
		return fmt.Errorf("invalid worksheet name")
	}
	for _, existing := range s.file.GetSheetList() {
		if strings.EqualFold(existing, name) && (op.Type != "rename_sheet" || existing != op.Sheet) {
			return fmt.Errorf("a worksheet with that name already exists")
		}
	}
	return nil
}

func inspectWorksheetOperation(content []byte, op Operation) (string, error) {
	reader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return "", err
	}
	parts := make(map[string]*zip.File, len(reader.File))
	for _, part := range reader.File {
		parts[path.Clean(part.Name)] = part
	}

	targetPart := ""
	if op.Type != "add_sheet" {
		workbook, err := readPackageXML[workbookPackage](parts, "xl/workbook.xml")
		if err != nil {
			return "", err
		}
		relationships, err := readPackageXML[packageRelationships](parts, "xl/_rels/workbook.xml.rels")
		if err != nil {
			return "", err
		}
		for _, sheet := range workbook.Sheets {
			if sheet.Name == op.Sheet {
				targetPart = resolvePackageTarget("xl/workbook.xml", relationshipTarget(relationships, sheet.RID))
				break
			}
		}
		if targetPart == "" || parts[targetPart] == nil || path.Dir(targetPart) != "xl/worksheets" {
			return "", fmt.Errorf("worksheet package cannot be edited")
		}
	}
	targetRelationships := path.Join(path.Dir(targetPart), "_rels", path.Base(targetPart)+".rels")
	for _, part := range reader.File {
		name := path.Clean(part.Name)
		lower := strings.ToLower(name)
		if !strings.HasPrefix(lower, "xl/") {
			continue
		}
		if op.Type != "add_sheet" && (strings.HasPrefix(lower, "xl/externallinks/") ||
			strings.HasPrefix(lower, "xl/pivotcache/") || strings.HasSuffix(lower, "vbaproject.bin")) {
			return "", fmt.Errorf("worksheet dependencies could not be verified")
		}
		extension := path.Ext(lower)
		if (extension != ".xml" && extension != ".rels") || (op.Type == "add_sheet" && name != "xl/workbook.xml") ||
			strings.HasPrefix(name, "xl/theme/") || name == "xl/sharedStrings.xml" || name == "xl/styles.xml" ||
			(op.Type == "delete_sheet" && name == targetRelationships) {
			continue
		}
		deletingCurrentPart := op.Type == "delete_sheet" && name == targetPart
		if err := inspectWorksheetReferences(part, op, deletingCurrentPart); err != nil {
			return "", err
		}
	}
	return targetPart, nil
}

func inspectWorksheetReferences(part *zip.File, op Operation, deletingPart bool) error {
	input, err := part.Open()
	if err != nil {
		return err
	}
	defer input.Close()
	decoder := xml.NewDecoder(input)
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("inspect worksheet dependencies: %w", err)
		}
		element, start := token.(xml.StartElement)
		if !start {
			continue
		}
		if element.Name.Local == "workbookProtection" {
			for _, attribute := range element.Attr {
				if attribute.Name.Local == "lockStructure" && attribute.Value != "0" && attribute.Value != "false" {
					return fmt.Errorf("workbook structure is protected")
				}
			}
		}
		if deletingPart && element.Name.Local == "tablePart" {
			return fmt.Errorf("worksheets with structured tables cannot be deleted")
		}
		if op.Type == "add_sheet" || deletingPart {
			continue
		}
		for _, attribute := range element.Attr {
			link := attribute.Name.Local == "location" || (attribute.Name.Local == "Target" && strings.HasPrefix(attribute.Value, "#"))
			if link {
				target, _ := url.PathUnescape(attribute.Value)
				if referencesWorksheet(attribute.Value, op.Sheet) || referencesWorksheet(target, op.Sheet) {
					return fmt.Errorf("another workbook item references this worksheet")
				}
			}
			if attribute.Name.Local == "sheet" && strings.EqualFold(attribute.Value, op.Sheet) {
				return fmt.Errorf("another workbook item references this worksheet")
			}
		}
		switch element.Name.Local {
		case "f", "formula", "formula1", "formula2", "definedName", "calculatedColumnFormula", "totalsRowFormula":
			var expression string
			if err := decoder.DecodeElement(&expression, &element); err != nil {
				return fmt.Errorf("read worksheet dependency: %w", err)
			}
			if referencesWorksheet(expression, op.Sheet) {
				return fmt.Errorf("a workbook formula or named range may reference this worksheet")
			}
		}
	}
}

// Excelize does not rewrite all formulas or package relationships on rename or
// deletion. Deny indirect and 3D references because their dependency cannot be
// determined from a single sheet qualifier.
func referencesWorksheet(expression, sheet string) bool {
	if strings.Contains(strings.ToUpper(expression), "INDIRECT") {
		return true
	}
	lastQualifier := strings.LastIndexByte(expression, '!')
	if lastQualifier < 0 {
		return false
	}
	if strings.Contains(expression[:lastQualifier], ":") {
		return true
	}
	quotedSheet := "'" + strings.ReplaceAll(sheet, "'", "''") + "'"
	for offset := 0; offset <= lastQualifier; {
		start := strings.IndexByte(expression[offset:], '!')
		if start < 0 {
			return false
		}
		prefix := strings.TrimRightFunc(expression[:offset+start], unicode.IsSpace)
		if hasFoldedSuffix(prefix, sheet) || hasFoldedSuffix(prefix, quotedSheet) {
			return true
		}
		offset += start + 1
	}
	return false
}

func hasFoldedSuffix(text, suffix string) bool {
	start := len(text)
	for range suffix {
		if start == 0 {
			return false
		}
		_, size := utf8.DecodeLastRuneInString(text[:start])
		start -= size
	}
	return strings.EqualFold(text[start:], suffix)
}

func (s *Session) applyWorksheetOperation(op Operation) error {
	switch op.Type {
	case "add_sheet":
		_, err := s.file.NewSheet(op.Sheet)
		return err
	case "rename_sheet":
		return s.file.SetSheetName(op.Sheet, op.NewName)
	case "delete_sheet":
		return s.file.DeleteSheet(op.Sheet)
	default:
		return fmt.Errorf("unsupported worksheet operation %q", op.Type)
	}
}

func validationDisplayWithoutSheet(state validationDisplayState, part string) validationDisplayState {
	if _, recorded := state[part]; !recorded {
		return state
	}
	next := maps.Clone(state)
	delete(next, part)
	return next
}
