package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

type PivotSpec struct {
	OutputSheet string `json:"outputSheet,omitempty" jsonschema:"An existing empty report worksheet for create_pivot only"`
	Rows        int    `json:"rows" jsonschema:"One-based source field for row categories"`
	Columns     int    `json:"columns" jsonschema:"One-based source field for column categories"`
	Values      int    `json:"values" jsonschema:"One-based source field containing numeric values"`
	Filter      int    `json:"filter,omitempty" jsonschema:"Optional one-based source field for the report filter"`
	Aggregate   string `json:"aggregate" jsonschema:"sum or count"`
}

func (s *Session) validatePivot(op Operation) error {
	pivot := op.Pivot
	if pivot == nil || pivot.OutputSheet == op.Sheet || !s.hasSheet(pivot.OutputSheet) {
		return fmt.Errorf("choose a separate existing empty worksheet for the report")
	}
	if strings.Contains(op.Sheet, "!") || strings.Contains(pivot.OutputSheet, "!") {
		return fmt.Errorf("pivot worksheet names cannot contain an exclamation mark")
	}
	if protection, present := s.protections[pivot.OutputSheet]; present && protection.cellsProtected {
		return fmt.Errorf("the report sheet is protected")
	}
	_, _, width, height, err := parseRange(op.Range)
	if err != nil || height < 2 || height > 501 || width > 32 {
		return fmt.Errorf("use a local range with 1 to 500 data rows and up to 32 columns")
	}
	selected := make(map[int]bool, 4)
	fields := []int{pivot.Rows, pivot.Columns, pivot.Values}
	if pivot.Filter != 0 {
		fields = append(fields, pivot.Filter)
	}
	for _, field := range fields {
		if field < 1 || field > width || selected[field] {
			return fmt.Errorf("row, column, value and filter fields must be distinct fields in the range")
		}
		selected[field] = true
	}
	if pivot.Aggregate != "sum" && pivot.Aggregate != "count" {
		return fmt.Errorf("choose sum or count")
	}
	return nil
}

type pivotPair struct{ row, column string }

type pivotDraft struct {
	options excelize.PivotTableOptions
	report  [][]any
	headers []string
}

func (s *Session) readPivot(op Operation) (pivotDraft, error) {
	spec := op.Pivot
	col, row, width, height, _ := parseRange(op.Range)
	cell := func(column, line int) string {
		address, _ := excelize.CoordinatesToCellName(col+column-1, row+line)
		return address
	}
	text := func(column, line int) (string, error) {
		address := cell(column, line)
		kind, err := s.file.GetCellType(op.Sheet, address)
		if err != nil || (kind != excelize.CellTypeSharedString && kind != excelize.CellTypeInlineString) {
			return "", fmt.Errorf("%s needs a stored text label", address)
		}
		value, err := s.file.GetCellValue(op.Sheet, address, excelize.Options{RawCellValue: true})
		if err != nil || value == "" || len(value) > 128 || strings.TrimSpace(value) != value {
			return "", fmt.Errorf("%s needs a nonempty text label up to 128 bytes", address)
		}
		return value, nil
	}
	headers := make([]string, width)
	seenHeaders := make(map[string]bool, width)
	for i := range headers {
		name, err := text(i+1, 0)
		if err != nil {
			return pivotDraft{}, err
		}
		key := strings.ToUpper(name)
		if seenHeaders[key] {
			return pivotDraft{}, fmt.Errorf("pivot source headers must be unique")
		}
		headers[i], seenHeaders[key] = name, true
	}
	rowKeys, columnKeys := map[string]string{}, map[string]string{}
	rows, columns := map[string]float64{}, map[string]float64{}
	values := make(map[pivotPair]float64)
	var total float64
	for n := 1; n < height; n++ {
		r, err := text(spec.Rows, n)
		if err != nil {
			return pivotDraft{}, err
		}
		c, err := text(spec.Columns, n)
		if err != nil {
			return pivotDraft{}, err
		}
		for _, label := range []struct {
			key    string
			values map[string]string
		}{{r, rowKeys}, {c, columnKeys}} {
			fold := strings.ToUpper(label.key)
			if other := label.values[fold]; other != "" && other != label.key {
				return pivotDraft{}, fmt.Errorf("pivot labels must have consistent letter case")
			}
			label.values[fold] = label.key
		}
		if spec.Filter > 0 {
			if _, err := text(spec.Filter, n); err != nil {
				return pivotDraft{}, err
			}
		}
		address := cell(spec.Values, n)
		formula, err := s.file.GetCellFormula(op.Sheet, address)
		if err != nil || formula != "" {
			return pivotDraft{}, fmt.Errorf("%s must contain a saved number", address)
		}
		raw, err := s.file.GetCellValue(op.Sheet, address, excelize.Options{RawCellValue: true})
		kind, kindErr := s.file.GetCellType(op.Sheet, address)
		number, parseErr := strconv.ParseFloat(raw, 64)
		if err != nil || kindErr != nil || (kind != excelize.CellTypeNumber && kind != excelize.CellTypeUnset) ||
			parseErr != nil || math.IsNaN(number) || math.IsInf(number, 0) || math.Abs(number) > 1e100 {
			return pivotDraft{}, fmt.Errorf("%s must contain a supported saved number", address)
		}
		if spec.Aggregate == "count" {
			number = 1
		}
		rows[r] += number
		columns[c] += number
		values[pivotPair{r, c}] += number
		total += number
	}
	if len(rows) > 32 || len(columns) > 32 {
		return pivotDraft{}, fmt.Errorf("a pivot report supports up to 32 distinct row and column labels each")
	}
	ordered := func(items map[string]float64) []string {
		keys := make([]string, 0, len(items))
		for name := range items {
			keys = append(keys, name)
		}
		sort.Slice(keys, func(i, j int) bool { return strings.ToUpper(keys[i]) < strings.ToUpper(keys[j]) })
		return keys
	}
	nativeRange := func(sheet, rangeRef string) string {
		return sheet + "!" + rangeRef
	}
	rowField, columnField, valueField := headers[spec.Rows-1], headers[spec.Columns-1], headers[spec.Values-1]
	draft := pivotDraft{
		headers: headers,
		options: excelize.PivotTableOptions{
			Name: "FoloomPivot", DataRange: nativeRange(op.Sheet, op.Range),
			Rows:           []excelize.PivotTableField{{Data: rowField}},
			Columns:        []excelize.PivotTableField{{Data: columnField}},
			Data:           []excelize.PivotTableField{{Data: valueField, Subtotal: spec.Aggregate}},
			RowGrandTotals: true, ColGrandTotals: true, ShowRowHeaders: true, ShowColHeaders: true,
		},
	}
	start := 1
	if spec.Filter > 0 {
		name := headers[spec.Filter-1]
		draft.options.Filter = []excelize.PivotTableField{{Data: name}}
		draft.report = append(draft.report, []any{name, "(All)"}, nil)
		start = 3
	}
	draft.report = append(draft.report, []any{spec.Aggregate + " - " + valueField, columnField})
	rowNames, columnNames := ordered(rows), ordered(columns)
	head := []any{rowField}
	for _, name := range columnNames {
		head = append(head, name)
	}
	draft.report = append(draft.report, append(head, "Total"))
	for _, row := range rowNames {
		line := []any{row}
		for _, column := range columnNames {
			value, found := values[pivotPair{row, column}]
			if found {
				line = append(line, value)
			} else {
				line = append(line, nil)
			}
		}
		draft.report = append(draft.report, append(line, rows[row]))
	}
	last := []any{"Total"}
	for _, colName := range columnNames {
		last = append(last, columns[colName])
	}
	last = append(last, total)
	draft.report = append(draft.report, last)
	end, _ := excelize.CoordinatesToCellName(len(last), len(draft.report))
	draft.options.PivotTableRange = nativeRange(spec.OutputSheet, fmt.Sprintf("A%d:%s", start, end))
	return draft, nil
}

const pivotWorkbookPath = "xl/workbook.xml"
const pivotWorkbookRels = "xl/_rels/workbook.xml.rels"
const pivotTablePath = "xl/pivotTables/pivotTable1.xml"
const pivotDefinitionPath = "xl/pivotCache/pivotCacheDefinition1.xml"
const pivotDefinitionRels = "xl/pivotTables/_rels/pivotTable1.xml.rels"

func attachPivotRelationship(original, generated map[string]*zip.File, partPath, kind, expected string, replacements, additions map[string][]byte) (string, error) {
	produced, err := readPackageXML[packageRelationships](generated, partPath)
	if err != nil {
		return "", err
	}
	var entry packageRelationship
	for _, relation := range produced.Items {
		if relation.Type != officeRelNS+"/"+kind || relation.Target != expected {
			continue
		}
		if entry.ID != "" {
			return "", fmt.Errorf("generated pivot relationship is ambiguous")
		}
		entry = relation
	}
	if entry.ID == "" || strings.ContainsAny(entry.ID, `<>"'& /`) {
		return "", fmt.Errorf("native pivot relationship could not be verified")
	}
	node := fmt.Appendf(nil, `<Relationship xmlns="%s" Id="%s" Type="%s" Target="%s"/>`, packageRelNS, entry.ID, entry.Type, entry.Target)
	if original[partPath] == nil {
		additions[partPath] = fmt.Appendf(nil, `<Relationships xmlns="%s">%s</Relationships>`, packageRelNS, node)
		return entry.ID, nil
	}
	current, err := readPackageXML[packageRelationships](original, partPath)
	if err != nil {
		return "", err
	}
	for _, relation := range current.Items {
		if relation.ID == entry.ID || relation.Type == entry.Type {
			return "", fmt.Errorf("existing pivot relationships will not be replaced")
		}
	}
	currentXML, err := readWorksheetForValidation(original[partPath])
	if err != nil {
		return "", err
	}
	replacements[partPath], err = appendPackageElement(currentXML, packageRelNS, "Relationships", node)
	return entry.ID, err
}

func insertPivotCache(data []byte, reference []byte) ([]byte, error) {
	reader := xml.NewDecoder(bytes.NewReader(data))
	depth := 0
	insert := -1
	for {
		start := int(reader.InputOffset())
		token, err := reader.Token()
		if err != nil {
			return nil, err
		}
		switch node := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 2 && node.Name.Space == spreadsheetNamespace {
				switch node.Name.Local {
				case "pivotCaches":
					return nil, fmt.Errorf("existing pivot caches will not be replaced")
				case "smartTagPr", "smartTagTypes", "webPublishing", "fileRecoveryPr", "webPublishObjects", "extLst":
					if insert < 0 {
						insert = start
					}
				}
			}
		case xml.EndElement:
			if depth == 1 {
				if insert < 0 {
					insert = start
				}
				return replaceValidationBytes(data, insert, insert, reference), nil
			}
			depth--
		}
	}
}

func renderPivotReportSheet(sheet []byte, report [][]any, requireEmpty bool) ([]byte, error) {
	reader := xml.NewDecoder(bytes.NewReader(sheet))
	depth := 0
	dataStart, dataEnd := -1, -1
	dimensionStart, dimensionEnd := -1, -1
	for {
		start := int(reader.InputOffset())
		token, err := reader.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch node := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 2 {
				if node.Name.Space != spreadsheetNamespace {
					return nil, fmt.Errorf("the report destination contains worksheet extensions")
				}
				switch node.Name.Local {
				case "sheetData":
					dataStart = start
				case "dimension":
					dimensionStart = start
				case "sheetPr", "sheetViews", "sheetFormatPr", "cols", "pageMargins", "pageSetup", "printOptions":
				default:
					return nil, fmt.Errorf("the report destination contains unsupported worksheet metadata")
				}
			}
			if requireEmpty && depth == 3 && dataStart >= 0 && dataEnd < 0 {
				return nil, fmt.Errorf("the report destination must contain no cells or custom rows")
			}
		case xml.EndElement:
			if depth == 2 && node.Name.Space == spreadsheetNamespace {
				switch node.Name.Local {
				case "sheetData":
					dataEnd = int(reader.InputOffset())
				case "dimension":
					dimensionEnd = int(reader.InputOffset())
				}
			}
			depth--
		}
	}
	if dataStart < 0 || dataEnd <= dataStart {
		return nil, fmt.Errorf("the report destination sheet data is unavailable")
	}
	var output bytes.Buffer
	fmt.Fprintf(&output, `<sheetData xmlns="%s">`, spreadsheetNamespace)
	width := 0
	for i, line := range report {
		if len(line) == 0 {
			continue
		}
		width = max(width, len(line))
		fmt.Fprintf(&output, `<row r="%d">`, i+1)
		for j, value := range line {
			address, _ := excelize.CoordinatesToCellName(j+1, i+1)
			switch typed := value.(type) {
			case string:
				fmt.Fprintf(&output, `<c r="%s" t="inlineStr"><is><t>`, address)
				if err := xml.EscapeText(&output, []byte(typed)); err != nil {
					return nil, err
				}
				output.WriteString("</t></is></c>")
			case float64:
				fmt.Fprintf(&output, `<c r="%s"><v>%s</v></c>`, address, strconv.FormatFloat(typed, 'g', -1, 64))
			}
		}
		output.WriteString("</row>")
	}
	output.WriteString("</sheetData>")
	result := replaceValidationBytes(sheet, dataStart, dataEnd, output.Bytes())
	if dimensionStart >= 0 && dimensionEnd <= dataStart {
		last, _ := excelize.CoordinatesToCellName(width, len(report))
		dim := fmt.Appendf(nil, `<dimension xmlns="%s" ref="A1:%s"/>`, spreadsheetNamespace, last)
		result = replaceValidationBytes(result, dimensionStart, dimensionEnd, dim)
	}
	return result, nil
}

func (s *Session) createNativePivot(content []byte, op Operation) ([]byte, error) {
	original, outputPart, _, err := conditionalPackageParts(content, op.Pivot.OutputSheet)
	if err != nil {
		return nil, err
	}
	if path.Dir(outputPart) != "xl/worksheets" {
		return nil, fmt.Errorf("the report needs a standard worksheet part")
	}
	for name := range original {
		if strings.HasPrefix(name, "xl/pivot") {
			return nil, fmt.Errorf("existing pivot tables and caches will not be modified")
		}
	}
	draft, err := s.readPivot(op)
	if err != nil {
		return nil, err
	}
	out, err := readWorksheetForValidation(original[outputPart])
	if err != nil {
		return nil, err
	}
	out, err = renderPivotReportSheet(out, draft.report, true)
	if err != nil {
		return nil, err
	}
	staged, err := excelize.OpenReader(bytes.NewReader(content))
	if err != nil {
		return nil, err
	}
	defer staged.Close()
	if err := staged.AddPivotTable(&draft.options); err != nil {
		return nil, err
	}
	output, err := staged.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	generated, _, _, err := conditionalPackageParts(output.Bytes(), op.Pivot.OutputSheet)
	if err != nil {
		return nil, err
	}
	replacements := map[string][]byte{outputPart: out}
	additions := make(map[string][]byte)
	for _, name := range []string{pivotDefinitionPath, pivotDefinitionRels, pivotTablePath} {
		additions[name], err = readWorksheetForValidation(generated[name])
		if err != nil {
			return nil, err
		}
	}
	additions[pivotTablePath], err = withPivotLayoutMetadata(additions[pivotTablePath], op.Pivot.Filter > 0)
	if err != nil {
		return nil, err
	}
	additions[pivotTablePath], err = markPivot(additions[pivotTablePath], additions[pivotDefinitionPath], out)
	if err != nil {
		return nil, err
	}

	id, err := attachPivotRelationship(original, generated, pivotWorkbookRels, "pivotCacheDefinition", "pivotCache/pivotCacheDefinition1.xml", replacements, additions)
	if err != nil {
		return nil, err
	}
	outputRels := path.Join(path.Dir(outputPart), "_rels", path.Base(outputPart)+".rels")
	if _, err := attachPivotRelationship(original, generated, outputRels, "pivotTable", "../pivotTables/pivotTable1.xml", replacements, additions); err != nil {
		return nil, err
	}
	var table struct {
		CacheID int `xml:"cacheId,attr"`
	}
	if err := xml.Unmarshal(additions[pivotTablePath], &table); err != nil || table.CacheID < 1 {
		return nil, fmt.Errorf("native pivot cache ID cannot be verified")
	}
	book, err := readWorksheetForValidation(original[pivotWorkbookPath])
	if err != nil {
		return nil, err
	}
	cache := fmt.Appendf(nil, `<pivotCaches xmlns="%s" xmlns:r="%s"><pivotCache cacheId="%d" r:id="%s"/></pivotCaches>`,
		spreadsheetNamespace, officeRelNS, table.CacheID, id)
	replacements[pivotWorkbookPath], err = insertPivotCache(book, cache)
	if err != nil {
		return nil, err
	}
	types, err := readWorksheetForValidation(original["[Content_Types].xml"])
	if err != nil {
		return nil, err
	}
	if bytes.Contains(types, []byte(pivotTablePath)) || bytes.Contains(types, []byte(pivotDefinitionPath)) {
		return nil, fmt.Errorf("existing pivot content type entries will not be replaced")
	}
	entries := fmt.Appendf(nil, `<Override xmlns="%s" PartName="/%s" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.pivotTable+xml"/><Override xmlns="%s" PartName="/%s" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.pivotCacheDefinition+xml"/>`,
		contentTypesNS, pivotTablePath, contentTypesNS, pivotDefinitionPath)
	replacements["[Content_Types].xml"], err = appendPackageElement(types, contentTypesNS, "Types", entries)
	if err != nil {
		return nil, err
	}
	return patchZIPParts(content, replacements, additions)
}
