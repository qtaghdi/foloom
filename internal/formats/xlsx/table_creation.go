package xlsx

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"
)

const (
	tableContentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.table+xml"
	packageRelNS     = "http://schemas.openxmlformats.org/package/2006/relationships"
	officeRelNS      = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	contentTypesNS   = "http://schemas.openxmlformats.org/package/2006/content-types"
)

var tableNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]{0,254}$`)
var rowColumnPattern = regexp.MustCompile(`(?i)^R[0-9]*C[0-9]*$`)

func (s *Session) validateTableCreation(op Operation) error {
	if op.TableFilter != nil {
		return fmt.Errorf("create a table before selecting filter values")
	}
	if !tableNamePattern.MatchString(op.TableName) || strings.EqualFold(op.TableName, "R") || strings.EqualFold(op.TableName, "C") || rowColumnPattern.MatchString(op.TableName) {
		return fmt.Errorf("table name must be a unique identifier of up to 255 characters")
	}
	if _, _, err := excelize.CellNameToCoordinates(op.TableName); err == nil {
		return fmt.Errorf("table name may not be a cell address")
	}
	if _, _, _, height, err := parseRange(op.Range); err != nil || height < 2 {
		return fmt.Errorf("table range must contain a header and at least one data row within the supported bounds")
	}
	for _, name := range s.file.GetDefinedName() {
		if strings.EqualFold(name.Name, op.TableName) {
			return fmt.Errorf("table name is already used by a defined name")
		}
	}
	return nil
}

func (s *Session) tableHeaders(op Operation) ([]string, error) {
	target, _ := validationRef(op.Range)
	merges, err := s.file.GetMergeCells(op.Sheet)
	if err != nil {
		return nil, err
	}
	for _, merge := range merges {
		existing, err := validationRef(merge.GetStartAxis() + ":" + merge.GetEndAxis())
		if err != nil || existing.intersects(target) {
			return nil, fmt.Errorf("table range overlaps a merged cell")
		}
	}
	seen := make(map[string]bool)
	headers := make([]string, 0, target.c2-target.c1+1)
	for column := target.c1; column <= target.c2; column++ {
		address, _ := excelize.CoordinatesToCellName(column, target.r1)
		kind, err := s.file.GetCellType(op.Sheet, address)
		if err != nil || (kind != excelize.CellTypeSharedString && kind != excelize.CellTypeInlineString) {
			return nil, fmt.Errorf("table header %s must contain saved text", address)
		}
		value, err := s.file.GetCellValue(op.Sheet, address, excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, err
		}
		key := strings.ToUpper(value)
		if value == "" || strings.TrimSpace(value) != value || len(utf16.Encode([]rune(value))) > 255 || strings.IndexFunc(value, unicode.IsControl) >= 0 || seen[key] {
			return nil, fmt.Errorf("table header %s must contain unique, nonempty trimmed text of up to 255 characters", address)
		}
		seen[key] = true
		headers = append(headers, value)
	}
	return headers, nil
}

type TableInfo struct {
	Name       string       `json:"name"`
	Range      string       `json:"range"`
	Style      string       `json:"style,omitempty"`
	Filterable bool         `json:"filterable,omitempty"`
	Filter     *TableFilter `json:"filter,omitempty"`
}

func (s *Session) tablesInRange(sheet string, c1, r1, c2, r2 int) ([]TableInfo, error) {
	tables, err := s.nativeTablesOnSheet(sheet)
	if err != nil {
		return nil, err
	}
	var result []TableInfo
	for _, table := range tables {
		if existing, err := validationRef(table.Ref); err == nil && existing.intersects(validationRect{c1, r1, c2, r2}) {
			result = append(result, TableInfo{Name: table.Name, Range: table.Ref, Style: table.Style.Name})
		}
	}
	return result, nil
}

type tableCandidate struct {
	ID      int    `xml:"id,attr"`
	Name    string `xml:"name,attr"`
	Display string `xml:"displayName,attr"`
	Ref     string `xml:"ref,attr"`
}

func addTableToWorkbook(content []byte, op Operation, headers []string) ([]byte, error) {
	parts, sheetPath, _, err := conditionalPackageParts(content, op.Sheet)
	if err != nil {
		return nil, err
	}
	if path.Dir(sheetPath) != "xl/worksheets" {
		return nil, fmt.Errorf("unsupported worksheet path for native table creation")
	}
	source, err := readWorksheetForValidation(parts[sheetPath])
	if err != nil {
		return nil, err
	}
	target, _ := validationRef(op.Range)
	relsPath := path.Join(path.Dir(sheetPath), "_rels", path.Base(sheetPath)+".rels")
	var relationshipBytes []byte
	if parts[relsPath] != nil {
		relationshipBytes, err = readWorksheetForValidation(parts[relsPath])
		if err != nil {
			return nil, err
		}
	}
	relationships := packageRelationships{}
	if relationshipBytes != nil {
		if err := xml.Unmarshal(relationshipBytes, &relationships); err != nil {
			return nil, err
		}
	}
	related := make(map[string]bool)
	rids := make(map[string]bool)
	for _, rel := range relationships.Items {
		rids[rel.ID] = true
		if strings.HasSuffix(rel.Type, "/table") {
			related[resolvePackageTarget(sheetPath, rel.Target)] = true
		}
	}
	for name := range related {
		if parts[name] == nil {
			return nil, fmt.Errorf("related table part is unavailable")
		}
	}
	id := 1
	for name, part := range parts {
		if !related[name] && (path.Dir(name) != "xl/tables" || path.Ext(name) != ".xml") {
			continue
		}
		raw, err := readWorksheetForValidation(part)
		if err != nil {
			return nil, err
		}
		var table tableCandidate
		if err := xml.Unmarshal(raw, &table); err != nil || table.ID < 1 || table.ID >= 1_000_000 {
			return nil, fmt.Errorf("could not inspect an existing table: %s", name)
		}
		id = max(id, table.ID+1)
		if strings.EqualFold(table.Name, op.TableName) || strings.EqualFold(table.Display, op.TableName) {
			return nil, fmt.Errorf("table name is already in use")
		}
		if related[name] {
			existing, err := validationRef(table.Ref)
			if err != nil || existing.intersects(target) {
				return nil, fmt.Errorf("table range overlaps an existing table")
			}
		}
	}
	tablePath := fmt.Sprintf("xl/tables/table%d.xml", id)
	for parts[tablePath] != nil {
		id++
		tablePath = fmt.Sprintf("xl/tables/table%d.xml", id)
	}
	number := 1
	for rids[fmt.Sprintf("rId%d", number)] {
		number++
	}
	rid := fmt.Sprintf("rId%d", number)
	updatedSheet, err := insertTableInWorksheet(source, target, rid)
	if err != nil {
		return nil, err
	}

	relationship := fmt.Appendf(nil, `<Relationship xmlns="%s" Id="%s" Type="%s/table" Target="../tables/%s"/>`, packageRelNS, rid, officeRelNS, path.Base(tablePath))
	types, err := readWorksheetForValidation(parts["[Content_Types].xml"])
	if err != nil {
		return nil, err
	}
	typeElement := fmt.Appendf(nil, `<Override xmlns="%s" PartName="/%s" ContentType="%s"/>`, contentTypesNS, tablePath, tableContentType)
	updatedTypes, err := appendPackageElement(types, contentTypesNS, "Types", typeElement)
	if err != nil {
		return nil, err
	}
	replacements := map[string][]byte{sheetPath: updatedSheet, "[Content_Types].xml": updatedTypes}
	encoded, err := encodeNativeTable(id, op, canonicalValidationRef(target), headers)
	if err != nil {
		return nil, err
	}
	additions := map[string][]byte{tablePath: encoded}
	if relationshipBytes == nil {
		additions[relsPath] = fmt.Appendf(nil, `<Relationships xmlns="%s">%s</Relationships>`, packageRelNS, relationship)
	} else if replacements[relsPath], err = appendPackageElement(relationshipBytes, packageRelNS, "Relationships", relationship); err != nil {
		return nil, err
	}
	return patchZIPParts(content, replacements, additions)
}

func appendPackageElement(source []byte, namespace, root string, element []byte) ([]byte, error) {
	decoder := xml.NewDecoder(bytes.NewReader(source))
	depth := 0
	startTagEnd, startTag := 0, 0
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("inspect %s package part: %w", root, err)
		}
		switch item := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				startTag, startTagEnd = start, int(decoder.InputOffset())
				if item.Name.Local != root || item.Name.Space != namespace {
					return nil, fmt.Errorf("unexpected %s package root", root)
				}
			}
		case xml.EndElement:
			if depth == 1 {
				if start == startTagEnd && bytes.HasSuffix(source[:start], []byte("/>")) {
					name := strings.FieldsFunc(string(source[startTag+1:start-2]), unicode.IsSpace)[0]
					return replaceValidationBytes(source, start-2, start, fmt.Appendf(nil, ">%s</%s>", element, name)), nil
				}
				return replaceValidationBytes(source, start, start, element), nil
			}
			depth--
		}
	}
}

func insertTableInWorksheet(source []byte, target validationRect, rid string) ([]byte, error) {
	decoder := xml.NewDecoder(bytes.NewReader(source))
	depth, insert := 0, -1
	groupStart, groupBody, groupEnd, groupClose, count := -1, -1, -1, -1, 0
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch element := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 && (element.Name.Space != spreadsheetNamespace || element.Name.Local != "worksheet") {
				return nil, fmt.Errorf("unsupported worksheet namespace for table creation")
			}
			if element.Name.Space != spreadsheetNamespace {
				continue
			}
			if depth == 2 {
				switch element.Name.Local {
				case "tableParts":
					if groupStart >= 0 {
						return nil, fmt.Errorf("ambiguous worksheet table group")
					}
					groupStart, groupBody = start, int(decoder.InputOffset())
				case "extLst":
					insert = start
				case "autoFilter", "sortState":
					if err := rejectTableRegionOverlap(element, target); err != nil {
						return nil, err
					}
				}
			}
			if depth == 3 && groupStart >= 0 && groupEnd < 0 && element.Name.Local == "tablePart" {
				count++
			}
			if element.Name.Local == "f" {
				for _, attr := range element.Attr {
					if attr.Name.Local == "t" && (attr.Value == "array" || attr.Value == "dataTable") {
						if err := rejectTableRegionOverlap(element, target); err != nil {
							return nil, err
						}
					}
				}
			}
		case xml.EndElement:
			if depth == 2 && element.Name.Local == "tableParts" && element.Name.Space == spreadsheetNamespace {
				groupClose, groupEnd = start, int(decoder.InputOffset())
			}
			if depth == 1 && insert < 0 {
				insert = start
			}
			depth--
		}
	}
	entry := fmt.Appendf(nil, `<tablePart xmlns="%s" xmlns:r="%s" r:id="%s"/>`, spreadsheetNamespace, officeRelNS, rid)
	if groupStart < 0 {
		if insert < 0 {
			return nil, fmt.Errorf("incomplete worksheet package part")
		}
		return replaceValidationBytes(source, insert, insert, fmt.Appendf(nil, `<tableParts xmlns="%s" count="1">%s</tableParts>`, spreadsheetNamespace, entry)), nil
	}
	before := validationCountAttribute.ReplaceAll(source[groupStart:groupBody], nil)
	if bytes.HasSuffix(before, []byte("/>")) || groupClose < groupBody {
		return nil, fmt.Errorf("unsupported empty worksheet table group")
	}
	group := fmt.Appendf(nil, `%s count="%d">%s%s%s`, before[:len(before)-1], count+1, source[groupBody:groupClose], entry, source[groupClose:groupEnd])
	return replaceValidationBytes(source, groupStart, groupEnd, group), nil
}

func rejectTableRegionOverlap(element xml.StartElement, target validationRect) error {
	for _, attr := range element.Attr {
		if attr.Name.Space == "" && attr.Name.Local == "ref" {
			existing, err := validationRef(attr.Value)
			if err == nil && !existing.intersects(target) {
				return nil
			}
			break
		}
	}
	return fmt.Errorf("table range overlaps an existing filter, sort region, or array formula")
}

func encodeNativeTable(id int, op Operation, ref string, headers []string) ([]byte, error) {
	var output bytes.Buffer
	fmt.Fprintf(&output, `<table xmlns="%s" id="%d" name="%s" displayName="%s" ref="%s" totalsRowShown="0">`, spreadsheetNamespace, id, op.TableName, op.TableName, ref)
	if op.TableAutoFilter == nil || *op.TableAutoFilter {
		fmt.Fprintf(&output, `<autoFilter ref="%s"/>`, ref)
	}
	fmt.Fprintf(&output, `<tableColumns count="%d">`, len(headers))
	for i, header := range headers {
		fmt.Fprintf(&output, `<tableColumn id="%d" name="`, i+1)
		if err := xml.EscapeText(&output, []byte(header)); err != nil {
			return nil, err
		}
		output.WriteString(`"/>`)
	}
	output.WriteString(`</tableColumns><tableStyleInfo name="TableStyleMedium2" showFirstColumn="0" showLastColumn="0" showRowStripes="1" showColumnStripes="0"/></table>`)
	return output.Bytes(), nil
}
