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
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

type calcAxisItem struct {
	Index  *int   `xml:"x,attr"`
	Type   string `xml:"t,attr"`
	Hidden bool   `xml:"h,attr"`
}

type calcAxisRow struct {
	Type  string `xml:"t,attr"`
	Items []struct {
		Index int `xml:"v,attr"`
	} `xml:"x"`
}

type calcReportLayout struct {
	Tag       string `xml:"tag,attr"`
	RowTotals *bool  `xml:"rowGrandTotals,attr"`
	ColTotals *bool  `xml:"colGrandTotals,attr"`
	Location  struct {
		Ref        string `xml:"ref,attr"`
		FirstRow   int    `xml:"firstDataRow,attr"`
		FirstCol   int    `xml:"firstDataCol,attr"`
		FirstLabel int    `xml:"firstHeaderRow,attr"`
		PageRows   int    `xml:"rowPageCount,attr"`
		PageCols   int    `xml:"colPageCount,attr"`
	} `xml:"location"`
	Fields []struct {
		Axis     string         `xml:"axis,attr"`
		Data     bool           `xml:"dataField,attr"`
		Subtotal string         `xml:"defaultSubtotal,attr"`
		Items    []calcAxisItem `xml:"items>item"`
	} `xml:"pivotFields>pivotField"`
	Rows     []nativePivotField `xml:"rowFields>field"`
	RowItems []calcAxisRow      `xml:"rowItems>i"`
	Cols     []nativePivotField `xml:"colFields>field"`
	ColItems []calcAxisRow      `xml:"colItems>i"`
	Pages    []struct {
		Index     *int       `xml:"fld,attr"`
		Hierarchy string     `xml:"hier,attr"`
		Extra     []xml.Attr `xml:",any,attr"`
	} `xml:"pageFields>pageField"`
	DataFields []struct {
		Name       string `xml:"name,attr"`
		Index      int    `xml:"fld,attr"`
		Aggregate  string `xml:"subtotal,attr"`
		ShowDataAs string `xml:"showDataAs,attr"`
	} `xml:"dataFields>dataField"`
}

type calcCacheDefinition struct {
	XMLName   xml.Name `xml:"http://schemas.openxmlformats.org/spreadsheetml/2006/main pivotCacheDefinition"`
	RecordsID string   `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
	Count     int      `xml:"recordCount,attr"`
	Source    struct {
		Type  string `xml:"type,attr"`
		Sheet struct {
			Name  string `xml:"name,attr"`
			Range string `xml:"ref,attr"`
			Sheet string `xml:"sheet,attr"`
		} `xml:"worksheetSource"`
	} `xml:"cacheSource"`
	Fields []struct {
		Name   string `xml:"name,attr"`
		Shared struct {
			Items []struct {
				XMLName xml.Name
				Value   string `xml:"v,attr"`
			} `xml:",any"`
		} `xml:"sharedItems"`
	} `xml:"cacheFields>cacheField"`
}

type calcCacheRecords struct {
	XMLName xml.Name `xml:"http://schemas.openxmlformats.org/spreadsheetml/2006/main pivotCacheRecords"`
	Count   int      `xml:"count,attr"`
	Rows    []struct {
		Items []struct {
			XMLName xml.Name
			Index   *int `xml:"v,attr"`
		} `xml:",any"`
	} `xml:"r"`
}

var calcPivotLayoutXML = map[string]string{
	"":                     "pivotTableDefinition",
	"pivotTableDefinition": "location pivotFields rowFields colFields rowItems colItems pageFields dataFields pivotTableStyleInfo",
	"pivotFields":          "pivotField", "pivotField": "items", "items": "item",
	"rowFields": "field", "colFields": "field", "rowItems": "i", "colItems": "i", "i": "x", "dataFields": "dataField", "pageFields": "pageField",
}

var calcPivotCacheXML = map[string]string{
	"": "pivotCacheDefinition", "pivotCacheDefinition": "cacheSource cacheFields", "cacheSource": "worksheetSource",
	"cacheFields": "cacheField", "cacheField": "sharedItems", "sharedItems": "n s m",
}

var calcPivotRecordsXML = map[string]string{
	"": "pivotCacheRecords", "pivotCacheRecords": "r", "r": "x",
}

// The imported path handles a Calc report with one field per role.
// The report definition, axis item maps, and styles stay in place.
func (s *Session) refreshCalcPivotValues(content []byte, output string, existing ownedPivot) ([]byte, error) {
	problem := fmt.Errorf("the imported pivot is outside the supported fixed-range refresh layout")
	if s.hasFormulas || !calcKnownTree(existing.table, calcPivotLayoutXML) || !calcKnownTree(existing.cache, calcPivotCacheXML) {
		return nil, problem
	}
	var layout calcReportLayout
	var cache calcCacheDefinition
	if xml.Unmarshal(existing.table, &layout) != nil || xml.Unmarshal(existing.cache, &cache) != nil ||
		layout.Tag != "" || layout.Location.FirstRow != 2 || layout.Location.FirstCol != 1 || layout.Location.FirstLabel != 1 ||
		layout.RowTotals != nil && !*layout.RowTotals || layout.ColTotals != nil && !*layout.ColTotals ||
		len(layout.Rows) != 1 || len(layout.Cols) != 1 || len(layout.DataFields) != 1 ||
		layout.DataFields[0].ShowDataAs != "" && layout.DataFields[0].ShowDataAs != "normal" ||
		cache.Count < 1 || cache.Count > 500 || cache.Source.Type != "worksheet" || cache.Source.Sheet.Name != "" || cache.RecordsID == "" {
		return nil, problem
	}
	rowField, columnField, valueField := layout.Rows[0].Index, layout.Cols[0].Index, layout.DataFields[0].Index
	op := Operation{Type: "create_pivot", Sheet: cache.Source.Sheet.Sheet, Range: cache.Source.Sheet.Range,
		Pivot: &PivotSpec{OutputSheet: output, Rows: rowField + 1, Columns: columnField + 1, Values: valueField + 1, Aggregate: layout.DataFields[0].Aggregate}}
	pageField, validPage := calcPivotPageField(layout)
	if !validPage {
		return nil, problem
	}
	op.Pivot.Filter = pageField + 1
	if !s.hasSheet(op.Sheet) || s.validatePivot(op) != nil {
		return nil, problem
	}
	col, row, width, height, _ := parseRange(op.Range)
	if width != len(cache.Fields) || width != len(layout.Fields) || height != cache.Count+1 ||
		!calcPivotFieldsAgree(layout, rowField, columnField, valueField, pageField) {
		return nil, problem
	}
	parts, _, _, err := conditionalPackageParts(content, output)
	if err != nil {
		return nil, err
	}
	if err := independentPivotWorksheets(parts, op.Sheet, output, existing.sheetPath); err != nil {
		return nil, err
	}
	recordsPath, err := localPartReference(parts, existing.cachePath, cache.RecordsID, "pivotCacheRecords")
	if err != nil || path.Dir(recordsPath) != "xl/pivotCache" {
		return nil, problem
	}
	if err := independentDrawingReference(parts, recordsPath, "xl/pivotCache", "pivotCacheRecords"); err != nil {
		return nil, err
	}
	recordsData, err := readWorksheetForValidation(parts[recordsPath])
	if err != nil {
		return nil, err
	}
	var records calcCacheRecords
	if !calcKnownTree(recordsData, calcPivotRecordsXML) || xml.Unmarshal(recordsData, &records) != nil || records.Count != cache.Count || len(records.Rows) != cache.Count {
		return nil, problem
	}
	indexes, err := s.calcPivotValueIndexes(op.Sheet, col, row, op.Pivot, records, cache)
	if err != nil {
		return nil, err
	}
	if op.Pivot.Aggregate == "count" {
		if err := checkCalcRecordsOwner(parts, existing.cachePath, cache.RecordsID, recordsPath); err != nil {
			return nil, err
		}
		return s.refreshCalcPivotCount(content, parts, existing, op, layout, cache, recordsPath, recordsData, indexes)
	}
	return s.refreshCalcPivotSum(content, parts, existing, op, layout, cache, recordsPath, recordsData, indexes)
}

func calcPivotPageField(layout calcReportLayout) (int, bool) {
	if len(layout.Pages) == 0 {
		return -1, layout.Location.PageRows == 0 && layout.Location.PageCols == 0
	}
	if len(layout.Pages) != 1 || layout.Pages[0].Index == nil || *layout.Pages[0].Index < 0 ||
		layout.Pages[0].Hierarchy != "-1" || len(layout.Pages[0].Extra) != 0 ||
		layout.Location.PageRows != 1 || layout.Location.PageCols != 1 {
		return -1, false
	}
	return *layout.Pages[0].Index, true
}

func calcPivotFieldsAgree(layout calcReportLayout, rowField, columnField, valueField, pageField int) bool {
	for index, field := range layout.Fields {
		switch index {
		case rowField:
			if field.Axis != "axisRow" || field.Subtotal != "0" || field.Data {
				return false
			}
		case columnField:
			if field.Axis != "axisCol" || field.Subtotal != "0" || field.Data {
				return false
			}
		case valueField:
			if field.Axis != "" || !field.Data {
				return false
			}
		case pageField:
			if field.Axis != "axisPage" || field.Subtotal != "" && field.Subtotal != "0" || field.Data || len(field.Items) == 0 {
				return false
			}
		default:
			if field.Axis != "" || field.Data || len(field.Items) != 0 {
				return false
			}
		}
	}
	return true
}

func (s *Session) calcPivotValueIndexes(sheet string, col, row int, spec *PivotSpec, records calcCacheRecords, cache calcCacheDefinition) ([]int, error) {
	problem := fmt.Errorf("the imported pivot cache indexes or source labels are different")
	indexes := make([]int, len(records.Rows))
	for i, record := range records.Rows {
		if len(record.Items) != len(cache.Fields) {
			return nil, problem
		}
		for j, item := range record.Items {
			if item.XMLName != (xml.Name{Space: spreadsheetNamespace, Local: "x"}) || item.Index == nil ||
				*item.Index < 0 || *item.Index >= len(cache.Fields[j].Shared.Items) {
				return nil, problem
			}
			index := *item.Index
			if j == spec.Values-1 {
				indexes[i] = index
				continue
			}
			address, _ := excelize.CoordinatesToCellName(col+j, row+i+1)
			cached := cache.Fields[j].Shared.Items[index]
			kind, err := s.file.GetCellType(sheet, address)
			value, readErr := s.file.GetCellValue(sheet, address, excelize.Options{RawCellValue: true})
			saved, valid := parseCalcCountItem(cached.XMLName.Local, cached.Value)
			current, currentValid := calcCountWorksheetItem(kind, value)
			isLabel := j == spec.Rows-1 || j == spec.Columns-1 || j == spec.Filter-1
			if cached.XMLName.Space != spreadsheetNamespace || err != nil || readErr != nil || !valid || !currentValid ||
				current != saved || isLabel && saved.kind != "s" {
				return nil, problem
			}
		}
	}
	return indexes, nil
}

func (s *Session) calcPivotReportChanges(op Operation, layout calcReportLayout, cache calcCacheDefinition, oldValues []float64) (map[string]calcNumberChange, error) {
	problem := fmt.Errorf("the imported pivot headers or report layout changed")
	firstRow := 0
	var selectedPages map[string]bool
	if op.Pivot.Filter != 0 {
		var valid bool
		selectedPages, valid = s.calcPivotPageSelection(op, layout, cache)
		if !valid {
			return nil, problem
		}
		firstRow = 2
	}
	oldDraft, err := s.readPivotValues(op, oldValues, selectedPages)
	if err != nil {
		return nil, err
	}
	newDraft, err := s.readPivotValues(op, nil, selectedPages)
	if err != nil {
		return nil, err
	}
	for i, field := range cache.Fields {
		if field.Name != newDraft.headers[i] {
			return nil, problem
		}
	}
	_, reportRange, _ := strings.Cut(oldDraft.options.PivotTableRange, "!")
	if reportRange != layout.Location.Ref || !calcAxesAgree(layout, cache, oldDraft.report[firstRow:], op.Pivot, selectedPages != nil) {
		return nil, problem
	}
	return s.calcReportChanges(op.Pivot.OutputSheet, layout, oldDraft, newDraft, firstRow)
}

func (s *Session) calcPivotPageSelection(op Operation, layout calcReportLayout, cache calcCacheDefinition) (map[string]bool, bool) {
	pageField := op.Pivot.Filter - 1
	items := cache.Fields[pageField].Shared.Items
	members := layout.Fields[pageField].Items
	if len(members) == len(items)+1 {
		last := members[len(members)-1]
		if last.Type != "default" || last.Index != nil || last.Hidden {
			return nil, false
		}
		members = members[:len(items)]
	}
	if len(items) != len(members) {
		return nil, false
	}
	seen := make(map[int]bool, len(items))
	names := make(map[string]bool, len(items))
	selected := make(map[string]bool, len(items))
	for _, item := range members {
		if item.Type != "" && item.Type != "data" || item.Index == nil || *item.Index < 0 || *item.Index >= len(items) || seen[*item.Index] ||
			items[*item.Index].XMLName != (xml.Name{Space: spreadsheetNamespace, Local: "s"}) {
			return nil, false
		}
		seen[*item.Index] = true
		name := items[*item.Index].Value
		key := strings.ToUpper(name)
		if name == "" || names[key] {
			return nil, false
		}
		names[key] = true
		if !item.Hidden {
			selected[name] = true
		}
	}
	raw := excelize.Options{RawCellValue: true}
	title, titleErr := s.file.GetCellValue(op.Pivot.OutputSheet, "A1", raw)
	selection, selectionErr := s.file.GetCellValue(op.Pivot.OutputSheet, "B1", raw)
	if titleErr != nil || selectionErr != nil || title != cache.Fields[pageField].Name {
		return nil, false
	}
	if len(selected) == len(members) && selection == "- all -" {
		return nil, true
	}
	if len(selected) == 1 && selected[selection] {
		return selected, true
	}
	return selected, len(selected) > 1 && len(selected) < len(members) && selection == "- multiple -"
}

func independentPivotWorksheets(parts map[string]*zip.File, source, output, outputPath string) error {
	problem := fmt.Errorf("the imported pivot needs uniquely registered local worksheets for its source and report")
	workbook, err := readPackageXML[workbookPackage](parts, pivotWorkbookPath)
	if err != nil {
		return err
	}
	workbookRels, err := readPackageXML[packageRelationships](parts, pivotWorkbookRels)
	if err != nil {
		return err
	}
	registered := make(map[string]string, 2)
	for _, sheet := range workbook.Sheets {
		if !strings.EqualFold(sheet.Name, source) && !strings.EqualFold(sheet.Name, output) {
			continue
		}
		if (sheet.Name != source && sheet.Name != output) || registered[sheet.Name] != "" {
			return problem
		}
		target, err := localPartReference(parts, pivotWorkbookPath, sheet.RID, "worksheet")
		if err != nil || path.Dir(target) != "xl/worksheets" {
			return problem
		}
		registrations := 0
		for _, current := range workbook.Sheets {
			if current.RID == sheet.RID {
				registrations++
			}
		}
		owners := 0
		for _, rel := range workbookRels.Items {
			if resolvePackageTarget(pivotWorkbookPath, rel.Target) == target {
				if rel.ID != sheet.RID || (rel.Mode != "" && rel.Mode != "Internal") {
					return problem
				}
				owners++
			}
		}
		if owners != 1 || registrations != 1 {
			return problem
		}
		registered[sheet.Name] = target
	}
	if registered[source] == "" || registered[output] != outputPath || registered[source] == outputPath {
		return problem
	}
	return nil
}

func calcKnownTree(data []byte, allowed map[string]string) bool {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	type parent struct {
		name string
		seen map[string]bool
	}
	stack := []parent{{seen: make(map[string]bool)}}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return len(stack) == 1
		}
		if err != nil {
			return false
		}
		switch node := token.(type) {
		case xml.StartElement:
			owner := stack[len(stack)-1]
			name := node.Name.Local
			if node.Name.Space != spreadsheetNamespace || !slices.Contains(strings.Fields(allowed[owner.name]), name) {
				return false
			}
			switch name {
			case "pivotField", "item", "field", "i", "x", "dataField", "cacheField", "n", "s", "r":
			default:
				if owner.seen[name] {
					return false
				}
				owner.seen[name] = true
			}
			if name == "worksheetSource" {
				for _, attr := range node.Attr {
					if attr.Name.Space != "" || (attr.Name.Local != "ref" && attr.Name.Local != "sheet") {
						return false
					}
				}
			}
			stack = append(stack, parent{name: name, seen: make(map[string]bool)})
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(bytes.TrimSpace(node)) != 0 {
				return false
			}
		case xml.Comment, xml.Directive:
			return false
		case xml.ProcInst:
			if node.Target != "xml" || len(stack) != 1 {
				return false
			}
		}
	}
}

func calcAxesAgree(layout calcReportLayout, cache calcCacheDefinition, report [][]any, spec *PivotSpec, pageSelected bool) bool {
	rowLabels := make([]any, 0, len(report)-3)
	for _, row := range report[2 : len(report)-1] {
		rowLabels = append(rowLabels, row[0])
	}
	colLabels := report[1][1 : len(report[1])-1]
	for _, axis := range []struct {
		index  int
		items  []calcAxisRow
		labels []any
	}{{spec.Rows - 1, layout.RowItems, rowLabels}, {spec.Columns - 1, layout.ColItems, colLabels}} {
		items, fields := cache.Fields[axis.index].Shared.Items, layout.Fields[axis.index].Items
		if len(fields) != len(items) || (!pageSelected && len(items) != len(axis.labels)) || len(axis.items) != len(axis.labels)+1 {
			return false
		}
		seen := make(map[int]bool, len(items))
		for _, field := range fields {
			if field.Hidden || field.Type != "" && field.Type != "data" || field.Index == nil ||
				*field.Index < 0 || *field.Index >= len(items) || seen[*field.Index] {
				return false
			}
			seen[*field.Index] = true
		}
		clear(seen)
		for j, entry := range axis.items {
			if j == len(axis.labels) {
				if entry.Type != "grand" {
					return false
				}
				break
			}
			if entry.Type != "" && entry.Type != "data" || len(entry.Items) != 1 {
				return false
			}
			index := entry.Items[0].Index
			if index < 0 || index >= len(fields) {
				return false
			}
			index = *fields[index].Index
			if seen[index] || items[index].XMLName.Local != "s" || items[index].Value != axis.labels[j] {
				return false
			}
			seen[index] = true
		}
	}
	return true
}

type calcNumberChange struct{ old, updated *float64 }

func (s *Session) calcReportChanges(sheet string, layout calcReportLayout, oldDraft, newDraft pivotDraft, firstRow int) (map[string]calcNumberChange, error) {
	changes := map[string]calcNumberChange{}
	raw := excelize.Options{RawCellValue: true}
	for i, row := range oldDraft.report[firstRow:] {
		for j, old := range row {
			address, _ := excelize.CoordinatesToCellName(j+1, firstRow+i+1)
			problem := fmt.Errorf("the imported pivot report no longer matches its cached values at %s", address)
			switch value := old.(type) {
			case string:
				target := value
				if i == 0 && j == 0 {
					caption := "Sum"
					if layout.DataFields[0].Aggregate == "count" {
						caption = "Count"
					}
					target = caption + " - " + oldDraft.options.Data[0].Data
					if layout.DataFields[0].Name != target {
						return nil, problem
					}
				}
				if (i == 1 && j == len(row)-1) || (i == len(oldDraft.report)-1-firstRow && j == 0) {
					target = "Total Result"
				}
				got, err := s.file.GetCellValue(sheet, address, raw)
				if err != nil || got != target {
					return nil, problem
				}
			case nil, float64:
				var oldNumber, newNumber *float64
				if expected, ok := value.(float64); ok {
					got, err := s.pivotSavedNumber(sheet, address)
					if err != nil || got != expected {
						return nil, problem
					}
					oldNumber = &expected
				} else {
					got, err := s.file.GetCellValue(sheet, address, raw)
					if err != nil || got != "" {
						return nil, problem
					}
				}
				next := newDraft.report[firstRow+i][j]
				if number, ok := next.(float64); ok {
					newNumber = &number
				} else if next != nil {
					return nil, problem
				}
				if value != next {
					changes[address] = calcNumberChange{oldNumber, newNumber}
				}
			}
		}
	}
	return changes, nil
}

type calcXMLSplice struct {
	start, end int
	updated    string
}

func applyCalcSplices(data []byte, splices []calcXMLSplice) []byte {
	var result bytes.Buffer
	result.Grow(len(data))
	position := 0
	for _, span := range splices {
		result.Write(data[position:span.start])
		result.WriteString(span.updated)
		position = span.end
	}
	result.Write(data[position:])
	return result.Bytes()
}

func patchCalcReportNumbers(data []byte, changes map[string]calcNumberChange) ([]byte, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	stack := []xml.Name{}
	address := ""
	seen := make(map[string]bool, len(changes))
	splices := make([]calcXMLSplice, 0, len(changes))
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch node := token.(type) {
		case xml.StartElement:
			stack = append(stack, node.Name)
			if calcReportCellPath(stack, false) {
				address = ""
				for _, a := range node.Attr {
					if a.Name == (xml.Name{Local: "r"}) {
						address = a.Value
					}
				}
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			change, ok := changes[address]
			if ok && calcReportCellPath(stack, true) {
				value, err := strconv.ParseFloat(string(node), 64)
				if seen[address] || err != nil || change.old == nil || change.updated == nil || value != *change.old {
					return nil, fmt.Errorf("ambiguous imported numeric report cell %s", address)
				}
				seen[address] = true
				splices = append(splices, calcXMLSplice{start, int(decoder.InputOffset()), strconv.FormatFloat(*change.updated, 'g', -1, 64)})
			}
		}
	}
	if len(seen) != len(changes) {
		return nil, fmt.Errorf("the imported pivot report cells could not be updated in place")
	}
	return applyCalcSplices(data, splices), nil
}

func calcReportCellPath(stack []xml.Name, value bool) bool {
	cell := [...]xml.Name{{Space: spreadsheetNamespace, Local: "worksheet"}, {Space: spreadsheetNamespace, Local: "sheetData"},
		{Space: spreadsheetNamespace, Local: "row"}, {Space: spreadsheetNamespace, Local: "c"}, {Space: spreadsheetNamespace, Local: "v"}}
	if value {
		return slices.Equal(stack, cell[:])
	}
	return slices.Equal(stack, cell[:4])
}

// Calc's indexed numeric field has this serialization. Validate every captured
// value against the parsed cache before touching the original bytes.
var calcNumericCacheItems = regexp.MustCompile(`<sharedItems containsSemiMixedTypes="0" containsString="0" containsNumber="1"( containsInteger="[01]")? minValue="([^"]+)" maxValue="([^"]+)" count="([0-9]+)">((?:<n v="[^"]+"/>)+)</sharedItems>`)
var calcNumericCacheItem = regexp.MustCompile(`<n v="([^"]+)"/>`)

type calcSharedItemSpan struct {
	start, headEnd, end int
	attributes          []xml.Attr
}

// Locate the shared dictionary for the selected source field without
// confusing it with a different numeric field in the same cache.
func calcSharedItemsAt(data []byte, field int) (calcSharedItemSpan, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	depth, fieldIndex := 0, -1
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err != nil {
			return calcSharedItemSpan{}, fmt.Errorf("the imported pivot value field has no supported cache dictionary")
		}
		switch element := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 3 && element.Name == (xml.Name{Space: spreadsheetNamespace, Local: "cacheField"}) {
				fieldIndex++
			}
			if depth == 4 && fieldIndex == field && element.Name == (xml.Name{Space: spreadsheetNamespace, Local: "sharedItems"}) {
				headEnd := int(decoder.InputOffset())
				if err := decoder.Skip(); err != nil {
					return calcSharedItemSpan{}, err
				}
				return calcSharedItemSpan{start, headEnd, int(decoder.InputOffset()), element.Attr}, nil
			}
		case xml.EndElement:
			depth--
		}
	}
}

func patchCalcSharedNumbers(data []byte, field int, old, updated []float64) ([]byte, error) {
	span, err := calcSharedItemsAt(data, field)
	if err != nil {
		return nil, err
	}
	dictionary := data[span.start:span.end]
	fields := calcNumericCacheItems.FindSubmatchIndex(dictionary)
	problem := fmt.Errorf("the imported pivot numeric cache could not be updated in place")
	if fields == nil || fields[0] != 0 || fields[1] != len(dictionary) {
		return nil, problem
	}
	numericStart, numericEnd := fields[10], fields[11]
	items := calcNumericCacheItem.FindAllSubmatchIndex(dictionary[numericStart:numericEnd], -1)
	if len(old) == 0 || len(updated) < len(old) || len(items) != len(old) || string(dictionary[fields[8]:fields[9]]) != strconv.Itoa(len(old)) {
		return nil, problem
	}
	var edits []calcXMLSplice
	oldMin, oldMax := old[0], old[0]
	for i, item := range items {
		start, end := numericStart+item[2], numericStart+item[3]
		previous, err := strconv.ParseFloat(string(dictionary[start:end]), 64)
		if err != nil || previous != old[i] {
			return nil, problem
		}
		oldMin, oldMax = min(oldMin, previous), max(oldMax, previous)
		if previous != updated[i] {
			edits = append(edits, calcXMLSplice{start, end, strconv.FormatFloat(updated[i], 'g', -1, 64)})
		}
	}
	var appended strings.Builder
	allInts := true
	newMin, newMax := updated[0], updated[0]
	for index, value := range updated {
		allInts = allInts && math.Trunc(value) == value
		newMin, newMax = min(newMin, value), max(newMax, value)
		if index >= len(old) {
			appended.WriteString(`<n v="` + strconv.FormatFloat(value, 'g', -1, 64) + `"/>`)
		}
	}

	attributeEnd := fields[4] - len(` minValue="`)
	attributeStart, originalFlag := attributeEnd, ""
	if fields[2] >= 0 {
		attributeStart, originalFlag = fields[2], string(dictionary[fields[2]:fields[3]])
	}
	newFlag := originalFlag
	if allInts {
		newFlag = ` containsInteger="1"`
	} else if originalFlag != "" {
		newFlag = ` containsInteger="0"`
	}
	var header []calcXMLSplice
	if originalFlag != newFlag {
		header = append(header, calcXMLSplice{attributeStart, attributeEnd, newFlag})
	}
	for _, bound := range []struct {
		start, end int
		old, next  float64
	}{{fields[4], fields[5], oldMin, newMin}, {fields[6], fields[7], oldMax, newMax}} {
		previous, err := strconv.ParseFloat(string(dictionary[bound.start:bound.end]), 64)
		if err != nil || previous != bound.old {
			return nil, problem
		}
		if previous != bound.next {
			header = append(header, calcXMLSplice{bound.start, bound.end, strconv.FormatFloat(bound.next, 'g', -1, 64)})
		}
	}
	if len(updated) > len(old) {
		header = append(header, calcXMLSplice{fields[8], fields[9], strconv.Itoa(len(updated))})
		edits = append(edits, calcXMLSplice{numericEnd, numericEnd, appended.String()})
	}
	replacement := applyCalcSplices(dictionary, append(header, edits...))
	return replaceValidationBytes(data, span.start, span.end, replacement), nil
}
