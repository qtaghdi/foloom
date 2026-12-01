package docx

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

const (
	spreadsheetNS            = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	spreadsheetContentType   = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"
	maxChartWorkbookBytes    = 2 << 20
	maxChartWorkbookExpanded = 8 << 20
	maxChartWorkbookParts    = 128
)

var chartCellRange = regexp.MustCompile(`^\$?([A-Z]{1,3})\$?([1-9][0-9]{0,6})(?::\$?([A-Z]{1,3})\$?([1-9][0-9]{0,6}))?$`)
var plainChartSheet = regexp.MustCompile(`^[A-Za-z0-9_.]+$`)

type chartWorkbook struct {
	filename string
	zip      *zip.Reader
	sheets   map[string]*chartWorksheet
}

type chartWorksheet struct {
	filename string
	data     []byte
	values   map[string]*node
}

type chartCell struct {
	sheet   *chartWorksheet
	address string
}

func (p *documentPackage) chartWorkbook(chartPath, relationshipID string) *chartWorkbook {
	if relationshipID == "" || strings.Count(relationshipID, " ") > 0 {
		return nil
	}
	relsPath := path.Join(path.Dir(chartPath), "_rels", path.Base(chartPath)+".rels")
	rels, err := parseXML(p.partData(relsPath, nil))
	if err != nil {
		return nil
	}
	for _, relation := range rels.children {
		if attribute(relation, "", "Id") != relationshipID || attribute(relation, "", "Type") != officeRelNS+"/package" ||
			attribute(relation, "", "TargetMode") == "External" {
			continue
		}
		filename := resolveChartRelatedPart(path.Dir(chartPath), attribute(relation, "", "Target"))
		if !embeddedChartWorkbookPath(filename) || p.chartWorkbookReferences[filename] != 1 {
			return nil
		}
		return openChartWorkbook(filename, p.partData(filename, nil))
	}
	return nil
}

func embeddedChartWorkbookPath(filename string) bool {
	return path.Dir(filename) == "word/embeddings" && strings.HasSuffix(strings.ToLower(filename), ".xlsx")
}

func resolveChartRelatedPart(base, target string) string {
	if target == "" || strings.ContainsAny(target, "\\%?#:\x00") {
		return ""
	}
	if strings.HasPrefix(target, "/") {
		return strings.TrimPrefix(path.Clean(target), "/")
	}
	return path.Join(base, target)
}

func openChartWorkbook(filename string, data []byte) *chartWorkbook {
	if len(data) == 0 || len(data) > maxChartWorkbookBytes {
		return nil
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(reader.File) > maxChartWorkbookParts {
		return nil
	}
	parts := make(map[string]*zip.File, len(reader.File))
	var total uint64
	for _, part := range reader.File {
		name := part.Name
		lower := strings.ToLower(name)
		if name == "" || name == "." || name == ".." || strings.HasPrefix(name, "../") || strings.HasPrefix(name, "/") ||
			strings.ContainsAny(name, "\\:%\x00") || path.Clean(name) != name || !part.Mode().IsRegular() || parts[lower] != nil ||
			part.Flags&1 != 0 || part.UncompressedSize64 > maxChartWorkbookExpanded-total ||
			strings.HasPrefix(lower, "_xmlsignatures/") || strings.Contains(lower, "vbaproject") ||
			strings.HasPrefix(lower, "xl/charts/") || strings.HasPrefix(lower, "xl/externallinks/") ||
			strings.HasPrefix(lower, "xl/pivot") || strings.HasPrefix(lower, "xl/tables/") ||
			lower == "xl/calcchain.xml" || lower == "xl/connections.xml" {
			return nil
		}
		parts[lower] = part
		total += part.UncompressedSize64
	}
	types := chartWorkbookXML(parts["[content_types].xml"])
	if types == nil || types.name.Space != "http://schemas.openxmlformats.org/package/2006/content-types" || types.name.Local != "Types" {
		return nil
	}
	mainCount := 0
	for _, n := range types.children {
		contentType := attribute(n, "", "ContentType")
		if strings.Contains(strings.ToLower(contentType), "macroenabled") {
			return nil
		}
		if attribute(n, "", "PartName") == "/xl/workbook.xml" && contentType == spreadsheetContentType {
			mainCount++
		}
	}
	workbook := chartWorkbookXML(parts["xl/workbook.xml"])
	if mainCount != 1 || workbook == nil || workbook.name.Space != spreadsheetNS || workbook.name.Local != "workbook" {
		return nil
	}
	for _, n := range workbook.children {
		switch n.name.Local {
		case "definedNames", "externalReferences", "extLst":
			return nil
		}
	}
	rels := chartWorkbookXML(parts["xl/_rels/workbook.xml.rels"])
	if rels == nil || rels.name.Space != packageRelNS || rels.name.Local != "Relationships" {
		return nil
	}
	paths := map[string]string{}
	seen := map[string]bool{}
	for _, rel := range rels.children {
		id := attribute(rel, "", "Id")
		mode := attribute(rel, "", "TargetMode")
		if rel.name.Space != packageRelNS || rel.name.Local != "Relationship" || id == "" || seen[id] || (mode != "" && mode != "Internal") {
			return nil
		}
		seen[id] = true
		if attribute(rel, "", "Type") == officeRelNS+"/worksheet" {
			paths[id] = resolveChartRelatedPart("xl", attribute(rel, "", "Target"))
		}
	}
	sheets := uniqueChildNS(workbook, spreadsheetNS, "sheets")
	if sheets == nil || len(sheets.children) == 0 || len(sheets.children) > 12 {
		return nil
	}
	result := &chartWorkbook{filename: filename, zip: reader, sheets: map[string]*chartWorksheet{}}
	used := map[string]bool{}
	for _, sheet := range sheets.children {
		name := strings.ToLower(attribute(sheet, "", "name"))
		sheetPath := paths[attribute(sheet, officeRelNS, "id")]
		part := parts[strings.ToLower(sheetPath)]
		if sheet.name.Space != spreadsheetNS || sheet.name.Local != "sheet" || name == "" || result.sheets[name] != nil ||
			part == nil || part.Name != sheetPath || used[sheetPath] || path.Dir(sheetPath) != "xl/worksheets" || !strings.HasSuffix(sheetPath, ".xml") {
			return nil
		}
		worksheet := readChartWorksheet(part)
		if worksheet == nil {
			return nil
		}
		used[sheetPath] = true
		result.sheets[name] = worksheet
	}
	return result
}

func chartWorkbookXML(part *zip.File) *node {
	if part == nil || part.UncompressedSize64 > maxChartWorkbookBytes {
		return nil
	}
	file, err := part.Open()
	if err != nil {
		return nil
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxChartWorkbookBytes+1))
	if err != nil || len(data) > maxChartWorkbookBytes {
		return nil
	}
	root, _ := parseXML(data)
	return root
}

func uniqueChildNS(parent *node, namespace, local string) *node {
	if parent == nil {
		return nil
	}
	var child *node
	for _, n := range parent.children {
		if n.name.Space == namespace && n.name.Local == local {
			if child != nil {
				return nil
			}
			child = n
		}
	}
	return child
}

func readChartWorksheet(part *zip.File) *chartWorksheet {
	root := chartWorkbookXML(part)
	if root == nil || root.name.Space != spreadsheetNS || root.name.Local != "worksheet" {
		return nil
	}
	for _, n := range root.children {
		switch n.name.Local {
		case "sheetProtection", "protectedRanges", "mergeCells", "drawing", "extLst", "tableParts":
			return nil
		}
	}
	rows := uniqueChildNS(root, spreadsheetNS, "sheetData")
	if rows == nil {
		return nil
	}
	result := &chartWorksheet{filename: part.Name, data: root.source, values: map[string]*node{}}
	seen := map[string]bool{}
	for _, row := range rows.children {
		if row.name.Space != spreadsheetNS || row.name.Local != "row" {
			return nil
		}
		for _, cell := range row.children {
			address := attribute(cell, "", "r")
			if cell.name.Space != spreadsheetNS || cell.name.Local != "c" || address == "" || seen[address] {
				return nil
			}
			seen[address] = true
			for _, child := range cell.children {
				if child.name.Space == spreadsheetNS && child.name.Local == "f" {
					return nil
				}
			}
			kind := attribute(cell, "", "t")
			value := singlePayload(cell)
			if (kind == "" || kind == "n") && attribute(cell, "", "cm") == "" && attribute(cell, "", "vm") == "" &&
				value != nil && value.name.Space == spreadsheetNS && value.name.Local == "v" && validChartValue(chartLeafText(value, root.source)) {
				result.values[address] = value
			}
		}
	}
	return result
}

func (workbook *chartWorkbook) referencedCells(formula string) []chartCell {
	sheetName, address, ok := strings.Cut(formula, "!")
	if !ok {
		return nil
	}
	if strings.HasPrefix(sheetName, "'") && strings.HasSuffix(sheetName, "'") && len(sheetName) > 2 {
		quoted := sheetName[1 : len(sheetName)-1]
		if strings.ContainsRune(strings.ReplaceAll(quoted, "''", ""), '\'') {
			return nil
		}
		sheetName = strings.ReplaceAll(quoted, "''", "'")
	} else if !plainChartSheet.MatchString(sheetName) {
		return nil
	}
	sheet := workbook.sheets[strings.ToLower(sheetName)]
	match := chartCellRange.FindStringSubmatch(address)
	if sheet == nil || match == nil {
		return nil
	}
	col, row, err := excelize.CellNameToCoordinates(match[1] + match[2])
	if err != nil {
		return nil
	}
	endCol, endRow := col, row
	if match[3] != "" {
		endCol, endRow, err = excelize.CellNameToCoordinates(match[3] + match[4])
	}
	if err != nil || (col != endCol && row != endRow) || endCol < col || endRow < row ||
		endCol-col+endRow-row >= maxChartPoints {
		return nil
	}
	var cells []chartCell
	for x := col; x <= endCol; x++ {
		for y := row; y <= endRow; y++ {
			name, err := excelize.CoordinatesToCellName(x, y)
			if err != nil {
				return nil
			}
			cells = append(cells, chartCell{sheet: sheet, address: name})
		}
	}
	return cells
}

func (workbook *chartWorkbook) bindSeries(series []chartSeries, refs []*node, data []byte) bool {
	claimed := make(map[chartCell]bool)
	valueRefs := make(map[*node]bool, len(series))
	for i := range series {
		entry := &series[i]
		if entry.ref == nil {
			return false
		}
		cells := workbook.referencedCells(chartLeafText(entry.ref, data))
		if len(cells) != len(entry.points) {
			return false
		}
		for j, cell := range cells {
			value := cell.sheet.values[cell.address]
			if claimed[cell] || value == nil || !sameChartNumber(value.text.String(), entry.points[j].text.String()) {
				return false
			}
			claimed[cell] = true
		}
		entry.cells = cells
		valueRefs[entry.ref] = true
	}
	for _, ref := range refs {
		if valueRefs[ref] {
			continue
		}
		cells := workbook.referencedCells(chartLeafText(ref, data))
		if len(cells) == 0 {
			return false
		}
		for _, cell := range cells {
			if claimed[cell] {
				return false
			}
		}
	}
	return true
}

func sameChartNumber(a, b string) bool {
	left, leftErr := strconv.ParseFloat(a, 64)
	right, rightErr := strconv.ParseFloat(b, 64)
	return leftErr == nil && rightErr == nil && left == right
}

func (workbook *chartWorkbook) replaceCell(cell chartCell, value string) ([]byte, error) {
	data := replaceChartText(cell.sheet.data, cell.sheet.values[cell.address], value)
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	if err := writer.SetComment(workbook.zip.Comment); err != nil {
		return nil, err
	}
	for _, part := range workbook.zip.File {
		if part.Name != cell.sheet.filename {
			if err := writer.Copy(part); err != nil {
				return nil, fmt.Errorf("copy embedded DOCX workbook part: %w", err)
			}
			continue
		}
		header := part.FileHeader
		updated, err := writer.CreateHeader(&header)
		if err != nil {
			return nil, fmt.Errorf("write embedded DOCX worksheet: %w", err)
		}
		if _, err := updated.Write(data); err != nil {
			return nil, fmt.Errorf("write embedded DOCX worksheet: %w", err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("finish embedded DOCX workbook: %w", err)
	}
	if output.Len() > maxChartWorkbookBytes || len(data) > maxChartWorkbookBytes {
		return nil, fmt.Errorf("updated embedded DOCX workbook exceeds limit")
	}
	return output.Bytes(), nil
}
