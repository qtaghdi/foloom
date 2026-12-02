package xlsx

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/xuri/excelize/v2"
)

// Column numbers are one-based within the table.
type TableFilter struct {
	Column int      `json:"column" jsonschema:"One-based column index within the table"`
	Values []string `json:"values" jsonschema:"Nonempty literal text values to keep visible"`
}

func isTableFilterOperation(kind string) bool {
	return kind == "set_table_filter" || kind == "clear_table_filter"
}

func validateTableFilter(op Operation) error {
	if op.TableAutoFilter != nil {
		return fmt.Errorf("filter operations do not set filter buttons")
	}
	if strings.TrimSpace(op.TableName) != op.TableName || op.TableName == "" {
		return fmt.Errorf("table name is required")
	}
	if op.Type == "clear_table_filter" {
		if op.TableFilter != nil {
			return fmt.Errorf("clearing a filter does not accept criteria")
		}
		return nil
	}
	if op.TableFilter == nil || !validTableFilter(*op.TableFilter) {
		return fmt.Errorf("expected a column and up to 100 nonempty text filter values")
	}
	return nil
}

func validTableFilter(filter TableFilter) bool {
	if filter.Column < 1 || len(filter.Values) < 1 || len(filter.Values) > 100 {
		return false
	}
	unique := make(map[string]bool)
	for _, value := range filter.Values {
		key := strings.ToUpper(value)
		if strings.TrimSpace(value) != value || value == "" || len(value) > 1024 ||
			strings.IndexFunc(value, unicode.IsControl) >= 0 || unique[key] {
			return false
		}
		unique[key] = true
	}
	return true
}

type tablePart struct {
	tableCandidate
	Columns []struct {
		Name string `xml:"name,attr"`
	} `xml:"tableColumns>tableColumn"`
	State                                                            *TableFilter
	locked                                                           bool
	filterStart, filterEnd, filterBody, criterionStart, criterionEnd int
	visibleHeaders                                                   bool
}

func readTablePart(data []byte) (tablePart, error) {
	var result tablePart
	if err := xml.Unmarshal(data, &result); err != nil {
		return result, err
	}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	depth := 0
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return result, err
		}
		switch node := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				result.visibleHeaders = node.Name.Local == "table" && node.Name.Space == spreadsheetNamespace
				for _, attr := range node.Attr {
					if attr.Name.Space == "" && ((attr.Name.Local == "headerRowCount" && attr.Value != "1") ||
						(attr.Name.Local == "totalsRowCount" && attr.Value != "0") ||
						(attr.Name.Local == "totalsRowShown" && attr.Value != "0" && attr.Value != "false")) {
						result.visibleHeaders = false
					}
				}
			}
			if depth == 2 && node.Name.Space == spreadsheetNamespace && node.Name.Local == "autoFilter" {
				if result.filterStart != 0 {
					result.locked = true
				}
				result.filterStart, result.filterBody = start, int(decoder.InputOffset())
				var ref string
				for _, attr := range node.Attr {
					if attr.Name.Space == "" && attr.Name.Local == "ref" {
						ref = attr.Value
					} else if !isXMLNamespaceAttribute(attr) {
						result.locked = true
					}
				}
				tableRect, tableErr := validationRef(result.Ref)
				filterRect, filterErr := validationRef(ref)
				result.locked = result.locked || tableErr != nil || filterErr != nil || filterRect != tableRect
			}
			if depth == 3 && result.filterStart > 0 && result.filterEnd == 0 {
				if node.Name.Space == spreadsheetNamespace && node.Name.Local == "sortState" {
					continue
				}
				if node.Name.Space != spreadsheetNamespace || node.Name.Local != "filterColumn" || result.criterionStart > 0 {
					result.locked = true
					continue
				}
				criteria, err := readTextFilter(decoder, node)
				if err != nil {
					return result, err
				}
				result.State = criteria
				result.criterionStart, result.criterionEnd = start, int(decoder.InputOffset())
				result.locked = result.locked || criteria == nil
				depth--
			}
		case xml.EndElement:
			if depth == 2 && node.Name.Space == spreadsheetNamespace && node.Name.Local == "autoFilter" {
				result.filterEnd = int(decoder.InputOffset())
			}
			depth--
		}
	}
	result.locked = result.locked || !result.visibleHeaders || result.filterStart == 0
	return result, nil
}

type filterElement struct {
	XMLName  xml.Name
	Attrs    []xml.Attr      `xml:",any,attr"`
	Children []filterElement `xml:",any"`
}

func readTextFilter(decoder *xml.Decoder, node xml.StartElement) (*TableFilter, error) {
	var content filterElement
	if err := decoder.DecodeElement(&content, &node); err != nil {
		return nil, err
	}
	id := -1
	for _, attr := range content.Attrs {
		switch {
		case attr.Name.Space == "" && attr.Name.Local == "colId":
			value, err := strconv.Atoi(attr.Value)
			if err == nil && value >= 0 && value < 16384 {
				id = value
			}
		case isXMLNamespaceAttribute(attr):
		case attr.Name.Space == "" && ((attr.Name.Local == "showButton" && (attr.Value == "1" || attr.Value == "true")) ||
			(attr.Name.Local == "hiddenButton" && (attr.Value == "0" || attr.Value == "false"))):
		default:
			return nil, nil
		}
	}
	if id < 0 || len(content.Children) != 1 {
		return nil, nil
	}
	filters := content.Children[0]
	if filters.XMLName != (xml.Name{Space: spreadsheetNamespace, Local: "filters"}) {
		return nil, nil
	}
	for _, attr := range filters.Attrs {
		if !isXMLNamespaceAttribute(attr) && !(attr.Name.Space == "" && attr.Name.Local == "blank" && (attr.Value == "0" || attr.Value == "false")) {
			return nil, nil
		}
	}
	criteria := TableFilter{Column: id + 1}
	for _, filter := range filters.Children {
		if filter.XMLName != (xml.Name{Space: spreadsheetNamespace, Local: "filter"}) || len(filter.Children) != 0 {
			return nil, nil
		}
		count := 0
		for _, attr := range filter.Attrs {
			if attr.Name.Space == "" && attr.Name.Local == "val" {
				count++
				criteria.Values = append(criteria.Values, attr.Value)
			} else if !isXMLNamespaceAttribute(attr) {
				return nil, nil
			}
		}
		if count != 1 {
			return nil, nil
		}
	}
	if !validTableFilter(criteria) {
		return nil, nil
	}
	return &criteria, nil
}

func patchTableFilter(source []byte, table tablePart, filter *TableFilter) ([]byte, error) {
	var criteria bytes.Buffer
	if filter != nil {
		fmt.Fprintf(&criteria, `<filterColumn xmlns="%s" colId="%d"><filters>`, spreadsheetNamespace, filter.Column-1)
		for _, value := range filter.Values {
			criteria.WriteString(`<filter val="`)
			if err := xml.EscapeText(&criteria, []byte(value)); err != nil {
				return nil, err
			}
			criteria.WriteString(`"/>`)
		}
		criteria.WriteString("</filters></filterColumn>")
	}
	if table.criterionStart != 0 {
		return replaceValidationBytes(source, table.criterionStart, table.criterionEnd, criteria.Bytes()), nil
	}
	if filter == nil {
		return source, nil
	}
	if bytes.HasSuffix(source[table.filterStart:table.filterBody], []byte("/>")) {
		ref := table.Ref
		rect, _ := validationRef(ref)
		tag := fmt.Appendf(nil, `<autoFilter xmlns="%s" ref="%s">%s</autoFilter>`, spreadsheetNamespace, canonicalValidationRef(rect), criteria.Bytes())
		return replaceValidationBytes(source, table.filterStart, table.filterEnd, tag), nil
	}
	return replaceValidationBytes(source, table.filterBody, table.filterBody, criteria.Bytes()), nil
}

func (s *Session) changeTableFilter(content []byte, op Operation) ([]byte, error) {
	parts, sheetPath, _, err := conditionalPackageParts(content, op.Sheet)
	if err != nil {
		return nil, err
	}
	relsPath := path.Join(path.Dir(sheetPath), "_rels", path.Base(sheetPath)+".rels")
	relationships, err := readPackageXML[packageRelationships](parts, relsPath)
	if err != nil {
		return nil, fmt.Errorf("worksheet has no native table relationships: %w", err)
	}
	var source []byte
	var table tablePart
	tablePath := ""
	otherRanges := make([]validationRect, 0)
	for _, relationship := range relationships.Items {
		if !strings.HasSuffix(relationship.Type, "/table") {
			continue
		}
		name := resolvePackageTarget(sheetPath, relationship.Target)
		raw, err := readWorksheetForValidation(parts[name])
		if err != nil {
			return nil, err
		}
		item, err := readTablePart(raw)
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(item.Name, op.TableName) {
			if tablePath != "" {
				return nil, fmt.Errorf("table name is ambiguous")
			}
			table, source, tablePath = item, raw, name
			continue
		}
		bounds, err := validationRef(item.Ref)
		if err != nil {
			return nil, err
		}
		otherRanges = append(otherRanges, bounds)
	}
	if tablePath == "" || table.locked {
		return nil, fmt.Errorf("table does not have editable text filter criteria")
	}
	if table.State == nil && op.TableFilter == nil {
		return content, nil
	}
	bounds, err := validationRef(table.Ref)
	if err != nil {
		return nil, err
	}
	if _, _, _, _, err := parseRange(table.Ref); err != nil || bounds.r2 <= bounds.r1 {
		return nil, fmt.Errorf("table range is outside the supported size")
	}
	for _, other := range otherRanges {
		if bounds.r1 <= other.r2 && other.r1 <= bounds.r2 {
			return nil, fmt.Errorf("another table shares these worksheet rows")
		}
	}
	oldHidden, err := s.filterHiddenRows(op.Sheet, bounds, table.State)
	if err != nil {
		return nil, err
	}
	newHidden, err := s.filterHiddenRows(op.Sheet, bounds, op.TableFilter)
	if err != nil {
		return nil, err
	}
	worksheet, err := readWorksheetForValidation(parts[sheetPath])
	if err != nil {
		return nil, err
	}
	newSheet, err := patchFilterRows(worksheet, bounds, oldHidden, newHidden)
	if err != nil {
		return nil, err
	}
	newTable, err := patchTableFilter(source, table, op.TableFilter)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(worksheet, newSheet) && bytes.Equal(source, newTable) {
		return content, nil
	}
	return replaceZIPParts(content, map[string][]byte{sheetPath: newSheet, tablePath: newTable})
}

func (s *Session) filterHiddenRows(sheet string, bounds validationRect, filter *TableFilter) (map[int]bool, error) {
	hidden := make(map[int]bool)
	if filter == nil {
		return hidden, nil
	}
	column := bounds.c1 + filter.Column - 1
	if column > bounds.c2 {
		return nil, fmt.Errorf("filter column is outside the table")
	}
	values := make(map[string]bool)
	for _, value := range filter.Values {
		values[strings.ToUpper(value)] = true
	}
	matched := make(map[string]bool)
	for row := bounds.r1 + 1; row <= bounds.r2; row++ {
		cell, _ := excelize.CoordinatesToCellName(column, row)
		kind, err := s.file.GetCellType(sheet, cell)
		if err != nil || (kind != excelize.CellTypeSharedString && kind != excelize.CellTypeInlineString) {
			return nil, fmt.Errorf("filter column must contain saved text in every data row")
		}
		formula, err := s.file.GetCellFormula(sheet, cell)
		if err != nil || formula != "" {
			return nil, fmt.Errorf("value filtering of formula cells is unavailable")
		}
		value, err := s.file.GetCellValue(sheet, cell, excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, err
		}
		key := strings.ToUpper(value)
		if values[key] {
			matched[key] = true
		} else {
			hidden[row] = true
		}
	}
	if len(matched) != len(values) {
		return nil, fmt.Errorf("filter values must match text in the selected column")
	}
	return hidden, nil
}

var hiddenRowAttribute = regexp.MustCompile(`\s+hidden\s*=\s*(?:"[^"]*"|'[^']*')`)

func patchFilterRows(source []byte, table validationRect, current, desired map[int]bool) ([]byte, error) {
	decoder := xml.NewDecoder(bytes.NewReader(source))
	last := 0
	var result bytes.Buffer
	seen := make(map[int]bool)
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		element, ok := token.(xml.StartElement)
		if !ok || element.Name.Space != spreadsheetNamespace {
			continue
		}
		if element.Name.Local == "autoFilter" || element.Name.Local == "sortState" {
			region := validationRect{c1: 1, r1: table.r1, c2: 16384, r2: table.r2}
			if err := rejectTableRegionOverlap(element, region); err != nil {
				return nil, fmt.Errorf("this table shares rows with a worksheet filter or sort")
			}
		}
		if element.Name.Local != "row" {
			continue
		}
		number, hidden, err := rowFilterAttributes(element)
		if err != nil {
			return nil, err
		}
		if number <= table.r1 || number > table.r2 {
			continue
		}
		if seen[number] || hidden != current[number] {
			return nil, fmt.Errorf("existing hidden rows do not match the saved table filter")
		}
		seen[number] = true
		if hidden == desired[number] {
			continue
		}
		end := int(decoder.InputOffset())
		tag := hiddenRowAttribute.ReplaceAll(source[start:end], nil)
		if desired[number] {
			at := len(tag) - 1
			if tag[at-1] == '/' {
				at--
			}
			tag = replaceValidationBytes(tag, at, at, []byte(` hidden="1"`))
		}
		result.Write(source[last:start])
		result.Write(tag)
		last = end
	}
	for row := range desired {
		if !seen[row] {
			return nil, fmt.Errorf("cannot change visibility of a missing table row")
		}
	}
	for row := range current {
		if !seen[row] {
			return nil, fmt.Errorf("cannot verify visibility of a missing table row")
		}
	}
	if last == 0 {
		return source, nil
	}
	result.Write(source[last:])
	return result.Bytes(), nil
}

func rowFilterAttributes(row xml.StartElement) (int, bool, error) {
	number, hidden := 0, false
	for _, attribute := range row.Attr {
		if attribute.Name.Space != "" {
			continue
		}
		switch attribute.Name.Local {
		case "r":
			number, _ = strconv.Atoi(attribute.Value)
		case "hidden":
			value, err := parseXMLBoolean(attribute.Value)
			if err != nil {
				return 0, false, err
			}
			hidden = value
		}
	}
	return number, hidden, nil
}

func (s *Session) tableVisibility(sheet string, tables []TableInfo, firstRow, lastRow int) []int {
	if len(tables) == 0 {
		return nil
	}
	var workbook workbookPackage
	var relationships packageRelationships
	if !s.loadConditionalPackageXML("xl/workbook.xml", &workbook) ||
		!s.loadConditionalPackageXML("xl/_rels/workbook.xml.rels", &relationships) {
		return nil
	}
	sheetPath, _ := conditionalPartPaths(workbook, relationships, sheet)
	relsPath := path.Join(path.Dir(sheetPath), "_rels", path.Base(sheetPath)+".rels")
	if !s.loadConditionalPackageXML(relsPath, &relationships) {
		return nil
	}
	names := make(map[string]int)
	for i, table := range tables {
		names[table.Name] = i
	}
	hasFilteredTable := false
	for _, rel := range relationships.Items {
		if !strings.HasSuffix(rel.Type, "/table") {
			continue
		}
		data := s.conditionalPackageBytes(resolvePackageTarget(sheetPath, rel.Target))
		if data == nil {
			continue
		}
		table, err := readTablePart(data)
		if index, ok := names[table.Name]; err == nil && ok {
			tables[index].Filterable = !table.locked
			tables[index].Filter = table.State
			hasFilteredTable = hasFilteredTable || table.criterionStart != 0
		}
	}
	if !hasFilteredTable {
		return nil
	}
	decoder := xml.NewDecoder(bytes.NewReader(s.conditionalPackageBytes(sheetPath)))
	var rows []int
	for {
		token, err := decoder.Token()
		if err != nil {
			return rows
		}
		if row, ok := token.(xml.StartElement); ok && row.Name == (xml.Name{Space: spreadsheetNamespace, Local: "row"}) {
			number, hidden, err := rowFilterAttributes(row)
			if err == nil && hidden && number >= firstRow && number <= lastRow {
				rows = append(rows, number)
			}
		}
	}
}
