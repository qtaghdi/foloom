package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

type tableLocation struct {
	parts           map[string]*zip.File
	worksheet, name string
	table           tablePart
	source          []byte
	others          []validationRect
}

func locateNativeTable(content []byte, op Operation) (tableLocation, error) {
	parts, sheetPath, _, err := conditionalPackageParts(content, op.Sheet)
	if err != nil {
		return tableLocation{}, err
	}
	relsPath := path.Join(path.Dir(sheetPath), "_rels", path.Base(sheetPath)+".rels")
	relationships, err := readPackageXML[packageRelationships](parts, relsPath)
	if err != nil {
		return tableLocation{}, fmt.Errorf("worksheet has no native table relationships: %w", err)
	}
	var source []byte
	var table tablePart
	tablePath := ""
	var otherRanges []validationRect
	for _, relationship := range relationships.Items {
		if !strings.HasSuffix(relationship.Type, "/table") {
			continue
		}
		name := resolvePackageTarget(sheetPath, relationship.Target)
		raw, err := readWorksheetForValidation(parts[name])
		if err != nil {
			return tableLocation{}, err
		}
		item, err := readTablePart(raw)
		if err != nil {
			return tableLocation{}, err
		}
		if strings.EqualFold(item.Name, op.TableName) {
			if tablePath != "" {
				return tableLocation{}, fmt.Errorf("table name is ambiguous")
			}
			table, source, tablePath = item, raw, name
			continue
		}
		bounds, err := validationRef(item.Ref)
		if err != nil {
			return tableLocation{}, err
		}
		otherRanges = append(otherRanges, bounds)
	}
	if tablePath == "" {
		return tableLocation{}, fmt.Errorf("native table %q was not found on this worksheet", op.TableName)
	}
	return tableLocation{parts: parts, worksheet: sheetPath, name: tablePath, table: table, source: source, others: otherRanges}, nil
}

type TableSort struct {
	Column     int  `json:"column" jsonschema:"One-based sort column within the table"`
	Descending bool `json:"descending,omitempty" jsonschema:"Sort largest or last first"`
}

func isTableManagementOperation(kind string) bool {
	return kind == "resize_table" || kind == "sort_table"
}

func validateTableManagement(op Operation) error {
	if strings.TrimSpace(op.TableName) != op.TableName || op.TableName == "" || op.TableFilter != nil || op.TableAutoFilter != nil {
		return fmt.Errorf("provide a table name and one table action")
	}
	if op.Type == "sort_table" {
		if op.TableSort == nil || op.TableSort.Column < 1 || op.Range != "" {
			return fmt.Errorf("provide a one-based sort column")
		}
		return nil
	}
	if _, _, _, height, err := parseRange(op.Range); err != nil || height < 2 || op.TableSort != nil {
		return fmt.Errorf("provide a new table range with a header and at least one data row")
	}
	return nil
}

func (s *Session) manageNativeTable(content []byte, op Operation) ([]byte, error) {
	loc, err := locateNativeTable(content, op)
	if err != nil {
		return nil, err
	}
	item := loc.table
	if item.locked || item.State != nil {
		return nil, fmt.Errorf("use a table with filter buttons and clear its filters first")
	}
	bounds, err := validationRef(item.Ref)
	if err != nil || len(item.Columns) != bounds.c2-bounds.c1+1 || bounds.r2 <= bounds.r1 {
		return nil, fmt.Errorf("cannot confirm the native table bounds")
	}
	if _, _, _, _, err := parseRange(item.Ref); err != nil {
		return nil, err
	}
	if op.Type == "resize_table" {
		return resizeNativeTable(content, loc, bounds, op.Range)
	}
	return s.sortNativeTable(content, loc, bounds, op)
}

var tableRefPattern = regexp.MustCompile(`\sref\s*=\s*(?:"[^"]*"|'[^']*')`)

func resizeNativeTable(content []byte, loc tableLocation, bounds validationRect, requested string) ([]byte, error) {
	next, _ := validationRef(requested)
	if next == bounds {
		return content, nil
	}
	if next.c1 != bounds.c1 || next.c2 != bounds.c2 || next.r1 != bounds.r1 {
		return nil, fmt.Errorf("resize must keep the existing header row and columns")
	}
	region := bounds
	region.r2 = max(bounds.r2, next.r2)
	for _, other := range loc.others {
		if region.intersects(other) {
			return nil, fmt.Errorf("table resize overlaps another table")
		}
	}
	sheet, err := readWorksheetForValidation(loc.parts[loc.worksheet])
	if err != nil {
		return nil, err
	}
	if _, err := inspectTableRows(sheet, region, false); err != nil {
		return nil, err
	}
	rootStart, rootEnd, sortStart, sortEnd, err := inspectSimpleTable(loc.source)
	if err != nil {
		return nil, err
	}
	source := loc.source
	if sortStart != 0 {
		source = replaceValidationBytes(source, sortStart, sortEnd, nil)
	}
	replacement := []byte(` ref="` + canonicalValidationRef(next) + `"`)
	out := replaceValidationBytes(source, loc.table.filterStart, loc.table.filterBody,
		tableRefPattern.ReplaceAll(loc.source[loc.table.filterStart:loc.table.filterBody], replacement))
	out = replaceValidationBytes(out, rootStart, rootEnd, tableRefPattern.ReplaceAll(out[rootStart:rootEnd], replacement))
	return replaceZIPParts(content, map[string][]byte{loc.name: out})
}

// inspectSimpleTable accepts plain headers and at most one value sort with a
// single condition written by Foloom. Other native table options stay intact
// and block modifications when their meaning could change.
func inspectSimpleTable(source []byte) (rootStart, rootEnd, sortStart, sortEnd int, err error) {
	reader := xml.NewDecoder(bytes.NewReader(source))
	var stack []string
	simpleSort := false
	for {
		start := int(reader.InputOffset())
		token, failure := reader.Token()
		if failure == io.EOF {
			return rootStart, rootEnd, sortStart, sortEnd, nil
		}
		if failure != nil {
			return 0, 0, 0, 0, failure
		}
		switch node := token.(type) {
		case xml.StartElement:
			parent := ""
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			stack = append(stack, node.Name.Local)
			if node.Name.Space != spreadsheetNamespace {
				return 0, 0, 0, 0, fmt.Errorf("unsupported table extension")
			}
			switch node.Name.Local {
			case "table":
				rootStart, rootEnd = start, int(reader.InputOffset())
				for _, attr := range node.Attr {
					if attr.Name.Local == "tableType" && attr.Value != "worksheet" {
						return 0, 0, 0, 0, fmt.Errorf("only local worksheet tables can be changed")
					}
				}
			case "autoFilter", "tableColumns", "tableStyleInfo", "tableColumn":
				if node.Name.Local == "tableColumn" {
					for _, attr := range node.Attr {
						if attr.Name.Local == "queryTableFieldId" || attr.Name.Local == "totalsRowFunction" {
							return 0, 0, 0, 0, fmt.Errorf("query and totals columns are unavailable")
						}
					}
				}
			case "sortState":
				if parent != "autoFilter" || sortStart != 0 {
					return 0, 0, 0, 0, fmt.Errorf("unsupported saved table sort")
				}
				sortStart = start
				for _, attr := range node.Attr {
					if attr.Name.Local != "ref" && !isXMLNamespaceAttribute(attr) {
						return 0, 0, 0, 0, fmt.Errorf("unsupported saved table sort")
					}
				}
			case "sortCondition":
				if parent != "sortState" || simpleSort {
					return 0, 0, 0, 0, fmt.Errorf("unsupported saved table sort")
				}
				simpleSort = true
				for _, attr := range node.Attr {
					if attr.Name.Local != "ref" && attr.Name.Local != "descending" && !isXMLNamespaceAttribute(attr) {
						return 0, 0, 0, 0, fmt.Errorf("unsupported saved table sort")
					}
				}
			default:
				return 0, 0, 0, 0, fmt.Errorf("unsupported table metadata: %s", node.Name.Local)
			}
		case xml.EndElement:
			if node.Name.Local == "sortState" {
				if !simpleSort {
					return 0, 0, 0, 0, fmt.Errorf("unsupported saved table sort")
				}
				sortEnd = int(reader.InputOffset())
			}
			stack = stack[:len(stack)-1]
		}
	}
}

type sortableCell struct {
	start, end int
	address    string
}

func inspectTableRows(source []byte, bounds validationRect, collect bool) (map[int][]sortableCell, error) {
	reader := xml.NewDecoder(bytes.NewReader(source))
	rows := make(map[int][]sortableCell)
	region := validationRect{c1: bounds.c1, r1: bounds.r1, c2: bounds.c2, r2: bounds.r2}
	active := 0
	var stack []xml.Name
	for {
		start := int(reader.InputOffset())
		token, err := reader.Token()
		if err == io.EOF {
			return rows, nil
		}
		if err != nil {
			return nil, err
		}
		switch node := token.(type) {
		case xml.StartElement:
			stack = append(stack, node.Name)
			if node.Name.Space != spreadsheetNamespace {
				if active != 0 {
					return nil, fmt.Errorf("table contains extended cell data")
				}
				continue
			}
			switch node.Name.Local {
			case "row":
				n, hidden, err := rowFilterAttributes(node)
				if err != nil {
					return nil, err
				}
				if n > bounds.r1 && n <= bounds.r2 {
					if hidden {
						return nil, fmt.Errorf("unhide table rows before changing the table")
					}
					active = n
				}
			case "mergeCell", "autoFilter", "sortState", "hyperlink":
				if err := rejectTableRegionOverlap(node, region); err != nil {
					return nil, fmt.Errorf("table overlaps unsupported %s", node.Name.Local)
				}
			case "f":
				for _, attr := range node.Attr {
					if attr.Name.Local == "ref" {
						if err := rejectTableRegionOverlap(node, region); err != nil {
							return nil, fmt.Errorf("table overlaps an array or shared formula")
						}
					}
				}
			case "c":
				if !collect || active == 0 || len(stack) != 4 || stack[2].Local != "row" {
					continue
				}
				address := ""
				plain := true
				for _, attr := range node.Attr {
					if attr.Name.Space == "" && attr.Name.Local == "r" {
						address = attr.Value
					} else if attr.Name.Space != "" || (attr.Name.Local != "s" && attr.Name.Local != "t") {
						plain = false
					}
				}
				col, row, err := excelize.CellNameToCoordinates(address)
				if err != nil || row != active {
					return nil, fmt.Errorf("table row contains ambiguous cell coordinates")
				}
				if col < bounds.c1 || col > bounds.c2 {
					continue
				}
				var properties struct {
					Formula   *string   `xml:"f"`
					Extension *struct{} `xml:"extLst"`
				}
				if err := reader.DecodeElement(&properties, &node); err != nil {
					return nil, err
				}
				stack = stack[:len(stack)-1]
				if !plain || properties.Formula != nil || properties.Extension != nil {
					return nil, fmt.Errorf("table contains formulas or extended cell data")
				}
				if col != bounds.c1+len(rows[active]) {
					return nil, fmt.Errorf("keep a stored value in every table cell before sorting")
				}
				rows[active] = append(rows[active], sortableCell{start: start, end: int(reader.InputOffset()), address: address})
			}
		case xml.EndElement:
			if node.Name.Space == spreadsheetNamespace && node.Name.Local == "row" {
				active = 0
			}
			stack = stack[:len(stack)-1]
		}
	}
}

func sortableWorkbook(loc tableLocation) error {
	for name, part := range loc.parts {
		if !strings.HasSuffix(name, ".xml") {
			continue
		}
		if path.Dir(name) != "xl/worksheets" && name != "xl/workbook.xml" {
			continue
		}
		data, err := readWorksheetForValidation(part)
		if err != nil {
			return err
		}
		reader := xml.NewDecoder(bytes.NewReader(data))
		for {
			token, err := reader.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			if node, ok := token.(xml.StartElement); ok && node.Name.Space == spreadsheetNamespace {
				switch node.Name.Local {
				case "f", "definedName":
					return fmt.Errorf("table sort is unavailable in a workbook with formulas or defined names")
				case "drawing", "legacyDrawing", "legacyDrawingHF", "oleObjects", "controls":
					if name == loc.worksheet {
						return fmt.Errorf("table sort is unavailable on a worksheet with attached objects")
					}
				}
			}
		}
	}
	return nil
}

var cellAddressPattern = regexp.MustCompile(`\sr\s*=\s*(?:"[A-Za-z]+[0-9]+"|'[A-Za-z]+[0-9]+')`)

func (s *Session) sortNativeTable(content []byte, loc tableLocation, bounds validationRect, op Operation) ([]byte, error) {
	col := bounds.c1 + op.TableSort.Column - 1
	if col > bounds.c2 || col < bounds.c1 {
		return nil, fmt.Errorf("sort column is outside the table")
	}
	if err := sortableWorkbook(loc); err != nil {
		return nil, err
	}
	_, _, sortStart, sortEnd, err := inspectSimpleTable(loc.source)
	if err != nil {
		return nil, err
	}
	sheet, err := readWorksheetForValidation(loc.parts[loc.worksheet])
	if err != nil {
		return nil, err
	}
	cells, err := inspectTableRows(sheet, bounds, true)
	if err != nil {
		return nil, err
	}
	type key struct {
		row    int
		text   string
		number float64
	}
	order := make([]key, 0, bounds.r2-bounds.r1)
	textKeys, numberKeys := false, false
	for row := bounds.r1 + 1; row <= bounds.r2; row++ {
		if len(cells[row]) != bounds.c2-bounds.c1+1 {
			return nil, fmt.Errorf("keep a stored value in every table cell before sorting")
		}
		address, _ := excelize.CoordinatesToCellName(col, row)
		kind, err := s.file.GetCellType(op.Sheet, address)
		if err != nil {
			return nil, err
		}
		value, err := s.file.GetCellValue(op.Sheet, address, excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, err
		}
		item := key{row: row}
		switch kind {
		case excelize.CellTypeSharedString, excelize.CellTypeInlineString:
			textKeys = true
			item.text = strings.ToUpper(value)
		case excelize.CellTypeNumber, excelize.CellTypeUnset:
			item.number, err = strconv.ParseFloat(value, 64)
			if err != nil || math.IsNaN(item.number) || math.IsInf(item.number, 0) {
				return nil, fmt.Errorf("sort keys must all be text or all be finite numbers")
			}
			numberKeys = true
		default:
			return nil, fmt.Errorf("sort keys must all be text or all be finite numbers")
		}
		if textKeys && numberKeys {
			return nil, fmt.Errorf("sort keys must all be text or all be finite numbers")
		}
		order = append(order, item)
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		comparison := strings.Compare(a.text, b.text)
		if numberKeys {
			comparison = 0
			if a.number < b.number {
				comparison = -1
			} else if a.number > b.number {
				comparison = 1
			}
		}
		if op.TableSort.Descending {
			return comparison > 0
		}
		return comparison < 0
	})
	var updated bytes.Buffer
	last := 0
	for i, item := range order {
		row := bounds.r1 + 1 + i
		if item.row == row {
			continue
		}
		for j, destination := range cells[row] {
			source := cells[item.row][j]
			raw := sheet[source.start:source.end]
			tag := bytes.IndexByte(raw, '>')
			if tag < 0 || len(cellAddressPattern.FindAllIndex(raw[:tag], -1)) != 1 || destination.start < last {
				return nil, fmt.Errorf("cannot safely rewrite a sorted cell address")
			}
			updated.Write(sheet[last:destination.start])
			updated.Write(cellAddressPattern.ReplaceAll(raw[:tag], []byte(` r="`+destination.address+`"`)))
			updated.Write(raw[tag:])
			last = destination.end
		}
	}
	updated.Write(sheet[last:])
	data := bounds
	data.r1++
	keyRange := data
	keyRange.c1, keyRange.c2 = col, col
	tag := fmt.Appendf(nil, `<sortState xmlns="%s" ref="%s"><sortCondition ref="%s" descending="%t"/></sortState>`,
		spreadsheetNamespace, canonicalValidationRef(data), canonicalValidationRef(keyRange), op.TableSort.Descending)
	var table []byte
	switch {
	case sortStart != 0:
		table = replaceValidationBytes(loc.source, sortStart, sortEnd, tag)
	case bytes.HasSuffix(loc.source[loc.table.filterStart:loc.table.filterBody], []byte("/>")):
		open := loc.source[loc.table.filterStart : loc.table.filterBody-2]
		whole := fmt.Appendf(nil, "%s>%s</%s>", open, tag, strings.Fields(string(open[1:]))[0])
		table = replaceValidationBytes(loc.source, loc.table.filterStart, loc.table.filterEnd, whole)
	default:
		table = replaceValidationBytes(loc.source, loc.table.filterBody, loc.table.filterBody, tag)
	}
	if bytes.Equal(loc.source, table) && bytes.Equal(sheet, updated.Bytes()) {
		return content, nil
	}
	return replaceZIPParts(content, map[string][]byte{loc.worksheet: updated.Bytes(), loc.name: table})
}
