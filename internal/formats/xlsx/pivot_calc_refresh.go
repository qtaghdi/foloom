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
	Index  int  `xml:"x,attr"`
	Hidden bool `xml:"h,attr"`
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
	} `xml:"location"`
	Fields []struct {
		Axis     string         `xml:"axis,attr"`
		Data     bool           `xml:"dataField,attr"`
		Subtotal string         `xml:"defaultSubtotal,attr"`
		Items    []calcAxisItem `xml:"items>item"`
	} `xml:"pivotFields>pivotField"`
	Rows       []nativePivotField `xml:"rowFields>field"`
	RowItems   []calcAxisRow      `xml:"rowItems>i"`
	Cols       []nativePivotField `xml:"colFields>field"`
	ColItems   []calcAxisRow      `xml:"colItems>i"`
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
	"pivotTableDefinition": "location pivotFields rowFields colFields rowItems colItems dataFields pivotTableStyleInfo",
	"pivotFields":          "pivotField", "pivotField": "items", "items": "item",
	"rowFields": "field", "colFields": "field", "rowItems": "i", "colItems": "i", "i": "x", "dataFields": "dataField",
}

var calcPivotCacheXML = map[string]string{
	"": "pivotCacheDefinition", "pivotCacheDefinition": "cacheSource cacheFields", "cacheSource": "worksheetSource",
	"cacheFields": "cacheField", "cacheField": "sharedItems", "sharedItems": "n s m",
}

var calcPivotRecordsXML = map[string]string{
	"": "pivotCacheRecords", "pivotCacheRecords": "r", "r": "x",
}

// The imported path handles only the unfiltered, three-field Calc layout. The
// existing report definition, axis item maps, and styles stay in place.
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
		len(layout.Rows) != 1 || layout.Rows[0].Index != 0 || len(layout.Cols) != 1 || layout.Cols[0].Index != 1 ||
		len(layout.DataFields) != 1 || layout.DataFields[0].Index != 2 || (layout.DataFields[0].Aggregate != "sum" && layout.DataFields[0].Aggregate != "count") ||
		layout.DataFields[0].ShowDataAs != "" && layout.DataFields[0].ShowDataAs != "normal" || len(layout.Fields) != 3 ||
		layout.Fields[0].Axis != "axisRow" || layout.Fields[1].Axis != "axisCol" || !layout.Fields[2].Data ||
		layout.Fields[0].Subtotal != "0" || layout.Fields[1].Subtotal != "0" ||
		cache.Count < 1 || cache.Count > 500 || cache.Source.Type != "worksheet" || cache.Source.Sheet.Name != "" || cache.RecordsID == "" || len(cache.Fields) != 3 {
		return nil, problem
	}
	op := Operation{Type: "create_pivot", Sheet: cache.Source.Sheet.Sheet, Range: cache.Source.Sheet.Range,
		Pivot: &PivotSpec{OutputSheet: output, Rows: 1, Columns: 2, Values: 3, Aggregate: layout.DataFields[0].Aggregate}}
	if !s.hasSheet(op.Sheet) || s.validatePivot(op) != nil {
		return nil, problem
	}
	col, row, width, height, _ := parseRange(op.Range)
	if width != 3 || height != cache.Count+1 {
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
	indexes, err := s.calcPivotValueIndexes(op.Sheet, col, row, records, cache)
	if err != nil {
		return nil, err
	}
	if op.Pivot.Aggregate == "count" {
		if err := checkCountRecordsOwner(parts, existing.cachePath, cache.RecordsID, recordsPath); err != nil {
			return nil, err
		}
		return s.refreshCalcPivotCount(content, parts, existing, op, layout, cache, recordsPath, recordsData, indexes)
	}
	values := make([]float64, len(cache.Fields[2].Shared.Items))
	for i, item := range cache.Fields[2].Shared.Items {
		value, err := strconv.ParseFloat(item.Value, 64)
		if item.XMLName != (xml.Name{Space: spreadsheetNamespace, Local: "n"}) || err != nil || math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 1e100 {
			return nil, problem
		}
		values[i] = value
	}
	replacements := make(map[int]float64, len(values))
	oldValues := make([]float64, cache.Count)
	for i, index := range indexes {
		address, _ := excelize.CoordinatesToCellName(col+2, row+i+1)
		value, err := s.pivotSavedNumber(op.Sheet, address)
		if err != nil {
			return nil, err
		}
		if prior, found := replacements[index]; found && prior != value {
			return nil, problem
		}
		replacements[index], oldValues[i] = value, values[index]
	}
	unique := make(map[float64]bool, len(values))
	newValues := make([]float64, len(values))
	for i := range values {
		value, ok := replacements[i]
		if !ok || unique[value] {
			return nil, problem
		}
		unique[value] = true
		newValues[i] = value
	}
	changes, err := s.calcPivotReportChanges(op, layout, cache, oldValues)
	if err != nil {
		return nil, err
	}
	if slices.Equal(values, newValues) {
		return content, nil
	}
	newSheet, err := patchCalcReportNumbers(existing.sheet, changes)
	if err != nil {
		return nil, err
	}
	newCache, err := patchCalcSharedNumbers(existing.cache, values, newValues)
	if err != nil {
		return nil, err
	}
	return replaceZIPParts(content, map[string][]byte{existing.sheetPath: newSheet, existing.cachePath: newCache})
}

func (s *Session) calcPivotValueIndexes(sheet string, col, row int, records calcCacheRecords, cache calcCacheDefinition) ([]int, error) {
	problem := fmt.Errorf("the imported pivot cache indexes or source labels are different")
	indexes := make([]int, len(records.Rows))
	for i, record := range records.Rows {
		if len(record.Items) != 3 {
			return nil, problem
		}
		for j, item := range record.Items {
			if item.XMLName != (xml.Name{Space: spreadsheetNamespace, Local: "x"}) || item.Index == nil ||
				*item.Index < 0 || *item.Index >= len(cache.Fields[j].Shared.Items) {
				return nil, problem
			}
			index := *item.Index
			if j == 2 {
				indexes[i] = index
				continue
			}
			address, _ := excelize.CoordinatesToCellName(col+j, row+i+1)
			cached := cache.Fields[j].Shared.Items[index]
			value, err := s.file.GetCellValue(sheet, address, excelize.Options{RawCellValue: true})
			if cached.XMLName != (xml.Name{Space: spreadsheetNamespace, Local: "s"}) || err != nil || value != cached.Value {
				return nil, problem
			}
		}
	}
	return indexes, nil
}

func (s *Session) calcPivotReportChanges(op Operation, layout calcReportLayout, cache calcCacheDefinition, oldValues []float64) (map[string]calcNumberChange, error) {
	problem := fmt.Errorf("the imported pivot headers or report layout changed")
	oldDraft, err := s.readPivotValues(op, oldValues)
	if err != nil {
		return nil, err
	}
	newDraft, err := s.readPivot(op)
	if err != nil {
		return nil, err
	}
	for i, field := range cache.Fields {
		if field.Name != newDraft.headers[i] {
			return nil, problem
		}
	}
	_, reportRange, _ := strings.Cut(oldDraft.options.PivotTableRange, "!")
	if reportRange != layout.Location.Ref || !calcAxesAgree(layout, cache, oldDraft) {
		return nil, problem
	}
	return s.calcReportChanges(op.Pivot.OutputSheet, layout, oldDraft, newDraft)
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

func calcAxesAgree(layout calcReportLayout, cache calcCacheDefinition, draft pivotDraft) bool {
	rowLabels := make([]any, 0, len(draft.report)-3)
	for _, row := range draft.report[2 : len(draft.report)-1] {
		rowLabels = append(rowLabels, row[0])
	}
	colLabels := draft.report[1][1 : len(draft.report[1])-1]
	for i, axis := range []struct {
		items  []calcAxisRow
		labels []any
	}{{layout.RowItems, rowLabels}, {layout.ColItems, colLabels}} {
		items, fields := cache.Fields[i].Shared.Items, layout.Fields[i].Items
		if len(fields) != len(items) || len(items) != len(axis.labels) || len(axis.items) != len(axis.labels)+1 {
			return false
		}
		seen := make(map[int]bool, len(items))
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
			if fields[index].Hidden {
				return false
			}
			index = fields[index].Index
			if index < 0 || index >= len(items) || seen[index] || items[index].Value != axis.labels[j] {
				return false
			}
			seen[index] = true
		}
	}
	return true
}

type calcNumberChange struct{ old, updated *float64 }

func (s *Session) calcReportChanges(sheet string, layout calcReportLayout, oldDraft, newDraft pivotDraft) (map[string]calcNumberChange, error) {
	changes := map[string]calcNumberChange{}
	raw := excelize.Options{RawCellValue: true}
	for i, row := range oldDraft.report {
		for j, old := range row {
			address, _ := excelize.CoordinatesToCellName(j+1, i+1)
			problem := fmt.Errorf("the imported pivot report no longer matches its cached values at %s", address)
			switch value := old.(type) {
			case string:
				target := value
				if i == 0 && j == 0 {
					caption := "Sum"
					if layout.DataFields[0].Aggregate == "count" {
						caption = "Count"
					}
					target = caption + " - " + oldDraft.headers[2]
					if layout.DataFields[0].Name != target {
						return nil, problem
					}
				}
				if (i == 1 && j == len(row)-1) || (i == len(oldDraft.report)-1 && j == 0) {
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
				next := newDraft.report[i][j]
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
var calcNumericCacheItems = regexp.MustCompile(`<sharedItems containsSemiMixedTypes="0" containsString="0" containsNumber="1" containsInteger="([01])" minValue="([^"]+)" maxValue="([^"]+)" count="([0-9]+)">((?:<n v="[^"]+"/>)+)</sharedItems>`)
var calcNumericCacheItem = regexp.MustCompile(`<n v="([^"]+)"/>`)

func patchCalcSharedNumbers(data []byte, old, updated []float64) ([]byte, error) {
	match := calcNumericCacheItems.FindAllSubmatchIndex(data, -1)
	problem := fmt.Errorf("the imported pivot numeric cache could not be updated in place")
	if len(match) != 1 {
		return nil, problem
	}
	fields := match[0]
	numericStart := fields[10]
	items := calcNumericCacheItem.FindAllSubmatchIndex(data[numericStart:fields[11]], -1)
	if len(old) == 0 || len(items) != len(old) || string(data[fields[8]:fields[9]]) != strconv.Itoa(len(old)) {
		return nil, problem
	}
	allInts := true
	minimum, maximum := updated[0], updated[0]
	splices := make([]calcXMLSplice, 0, len(updated)+3)
	for i, value := range updated {
		item := items[i]
		start, end := numericStart+item[2], numericStart+item[3]
		previous, err := strconv.ParseFloat(string(data[start:end]), 64)
		if err != nil || previous != old[i] {
			return nil, problem
		}
		minimum, maximum = min(minimum, value), max(maximum, value)
		allInts = allInts && math.Trunc(value) == value
		if previous != value {
			splices = append(splices, calcXMLSplice{start, end, strconv.FormatFloat(value, 'g', -1, 64)})
		}
	}
	intFlag := "0"
	if allInts {
		intFlag = "1"
	}
	headers := []calcXMLSplice{{fields[2], fields[3], intFlag}, {fields[4], fields[5], strconv.FormatFloat(minimum, 'g', -1, 64)}, {fields[6], fields[7], strconv.FormatFloat(maximum, 'g', -1, 64)}}
	return applyCalcSplices(data, append(headers, splices...)), nil
}
