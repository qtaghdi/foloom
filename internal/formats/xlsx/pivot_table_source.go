package xlsx

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"path"
	"strings"
)

type pivotTableSource struct {
	sheet, name, bounds string
	headers             []string
}

type nativeSheetTable struct {
	tableCandidate
	Style struct {
		Name string `xml:"name,attr"`
	} `xml:"tableStyleInfo"`
}

// Read local table relationships using OPC resolution for relative and
// package-absolute targets. Excelize's table listing skips absolute targets.
func (s *Session) nativeTablesOnSheet(sheet string) ([]nativeSheetTable, error) {
	var workbook workbookPackage
	var relations packageRelationships
	if !s.loadConditionalPackageXML(pivotWorkbookPath, &workbook) ||
		!s.loadConditionalPackageXML(pivotWorkbookRels, &relations) {
		return nil, nil
	}
	sheetPath, _ := conditionalPartPaths(workbook, relations, sheet)
	relationships := s.conditionalPackageBytes(partRelationshipsPath(sheetPath))
	if relationships == nil {
		return nil, nil
	}
	var rels packageRelationships
	if err := xml.Unmarshal(relationships, &rels); err != nil {
		return nil, err
	}
	targets := make(map[string]string)
	absolute := false
	for _, rel := range rels.Items {
		if rel.Type == officeRelNS+"/table" && rel.Mode != "External" && !strings.ContainsAny(rel.Target, ":?#\\") {
			linked := resolvePackageTarget(sheetPath, rel.Target)
			if _, exists := targets[rel.ID]; exists {
				return nil, fmt.Errorf("ambiguous native table relationship")
			}
			targets[rel.ID] = linked
			absolute = absolute || strings.HasPrefix(rel.Target, "/")
		}
	}
	if len(targets) == 0 {
		return nil, nil
	}
	if !absolute {
		// Use the already-loaded worksheet when Excelize can resolve its
		// relationships without parsing the worksheet XML again.
		rows, err := s.file.GetTables(sheet)
		if err != nil {
			return nil, err
		}
		tables := make([]nativeSheetTable, 0, len(rows))
		for _, row := range rows {
			table := nativeSheetTable{tableCandidate: tableCandidate{Name: row.Name, Ref: row.Range}}
			table.Style.Name = row.StyleName
			tables = append(tables, table)
		}
		return tables, nil
	}
	var worksheet struct {
		Tables []struct {
			ID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"tableParts>tablePart"`
	}
	if !s.loadConditionalPackageXML(sheetPath, &worksheet) {
		return nil, fmt.Errorf("could not inspect worksheet table references")
	}
	var tables []nativeSheetTable
	for _, ref := range worksheet.Tables {
		var table nativeSheetTable
		if target := targets[ref.ID]; target != "" {
			if !s.loadConditionalPackageXML(target, &table) {
				return nil, fmt.Errorf("could not inspect native table")
			}
			tables = append(tables, table)
		}
	}
	return tables, nil
}

func (s *Session) resolvePivotTableSource(content []byte, requestedSheet, name string) (pivotTableSource, error) {
	sourceSheet := ""
	for _, sheet := range s.file.GetSheetList() {
		tables, err := s.nativeTablesOnSheet(sheet)
		if err != nil {
			return pivotTableSource{}, err
		}
		for _, table := range tables {
			if strings.EqualFold(table.Name, name) {
				if sourceSheet != "" {
					return pivotTableSource{}, fmt.Errorf("the pivot source table name is ambiguous")
				}
				sourceSheet = sheet
			}
		}
	}
	for _, defined := range s.file.GetDefinedName() {
		if strings.EqualFold(defined.Name, name) {
			return pivotTableSource{}, fmt.Errorf("the pivot source table shares a defined name")
		}
	}
	if sourceSheet == "" || (requestedSheet != "" && sourceSheet != requestedSheet) {
		return pivotTableSource{}, fmt.Errorf("the local pivot source table could not be verified")
	}
	loc, err := locateNativeTable(content, Operation{Sheet: sourceSheet, TableName: name})
	if err != nil {
		return pivotTableSource{}, err
	}
	if !loc.table.visibleHeaders || loc.table.Display != loc.table.Name {
		return pivotTableSource{}, fmt.Errorf("the pivot source needs a local worksheet table with saved headers and no totals")
	}
	if path.Dir(loc.name) != "xl/tables" {
		return pivotTableSource{}, fmt.Errorf("the pivot source needs a standard worksheet table part")
	}
	if err := independentDrawingReference(loc.parts, loc.name, "xl/worksheets", "table"); err != nil {
		return pivotTableSource{}, err
	}
	if _, _, _, _, err := inspectSimpleTable(loc.source); err != nil {
		return pivotTableSource{}, err
	}
	headers := make([]string, len(loc.table.Columns))
	for i, column := range loc.table.Columns {
		headers[i] = column.Name
	}
	return pivotTableSource{sheet: sourceSheet, name: loc.table.Name, bounds: loc.table.Ref, headers: headers}, nil
}

func namePivotCacheSource(data []byte, table string) ([]byte, error) {
	start, end, err := pivotStartElement(data, "worksheetSource", 3)
	if err != nil {
		return nil, err
	}
	// Preserve the generator's explicit end tag (or self-closing syntax).
	attributeEnd := end - 1
	if data[attributeEnd-1] == '/' {
		attributeEnd--
	}
	var target bytes.Buffer
	target.WriteString(`<worksheetSource name="`)
	if err := xml.EscapeText(&target, []byte(table)); err != nil {
		return nil, err
	}
	target.WriteByte('"')
	return replaceValidationBytes(data, start, attributeEnd, target.Bytes()), nil
}
