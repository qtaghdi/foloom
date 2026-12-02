package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

type PivotSpec struct {
	OutputSheet string `json:"outputSheet,omitempty" jsonschema:"An existing empty report worksheet for create_pivot only"`
	Rows        int    `json:"rows" jsonschema:"One-based source field for row categories"`
	Columns     int    `json:"columns" jsonschema:"One-based source field for column categories"`
	Values      int    `json:"values" jsonschema:"One-based source field for saved numbers in sum or stored nonblank values in count"`
	Filter      int    `json:"filter,omitempty" jsonschema:"Optional one-based source field for the report filter"`
	Aggregate   string `json:"aggregate" jsonschema:"sum or count"`
}

func (s *Session) validatePivotTarget(op Operation) error {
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
	return nil
}

func (s *Session) validatePivot(op Operation) error {
	if err := s.validatePivotTarget(op); err != nil {
		return err
	}
	pivot := op.Pivot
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
	return s.readPivotValues(op, nil, "")
}

func (s *Session) readPivotValues(op Operation, cached []float64, selectedPage string) (pivotDraft, error) {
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
		if spec.Filter > 0 {
			page, err := text(spec.Filter, n)
			if err != nil {
				return pivotDraft{}, err
			}
			if selectedPage != "" && page != selectedPage {
				continue
			}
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
		address := cell(spec.Values, n)
		var number float64
		switch {
		case cached != nil:
			number = cached[n-1]
			if spec.Aggregate == "count" && number == 0 {
				continue
			}
		case spec.Aggregate == "count":
			present, err := s.pivotSavedNonempty(op.Sheet, address)
			if err != nil {
				return pivotDraft{}, err
			}
			if !present {
				continue
			}
			number = 1
		default:
			number, err = s.pivotSavedNumber(op.Sheet, address)
			if err != nil {
				return pivotDraft{}, err
			}
		}
		rows[r] += number
		columns[c] += number
		values[pivotPair{r, c}] += number
		total += number
	}
	if len(rowKeys) > 32 || len(columnKeys) > 32 {
		return pivotDraft{}, fmt.Errorf("a pivot report supports up to 32 distinct row and column labels each")
	}
	ordered := func(items map[string]string) []string {
		keys := make([]string, 0, len(items))
		for _, name := range items {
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
		caption := "(All)"
		if selectedPage != "" {
			caption = selectedPage
		}
		draft.report = append(draft.report, []any{name, caption}, nil)
		start = 3
	}
	draft.report = append(draft.report, []any{spec.Aggregate + " - " + valueField, columnField})
	rowNames, columnNames := ordered(rowKeys), ordered(columnKeys)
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
		draft.report = append(draft.report, append(line, pivotReportTotal(rows, row)))
	}
	last := []any{"Total"}
	for _, colName := range columnNames {
		last = append(last, pivotReportTotal(columns, colName))
	}
	if len(values) > 0 {
		last = append(last, total)
	} else {
		last = append(last, nil)
	}
	draft.report = append(draft.report, last)
	end, _ := excelize.CoordinatesToCellName(len(last), len(draft.report))
	draft.options.PivotTableRange = nativeRange(spec.OutputSheet, fmt.Sprintf("A%d:%s", start, end))
	return draft, nil
}

func pivotReportTotal(totals map[string]float64, label string) any {
	if value, present := totals[label]; present {
		return value
	}
	return nil
}

func (s *Session) pivotSavedNonempty(sheet, address string) (bool, error) {
	formula, err := s.file.GetCellFormula(sheet, address)
	if err != nil || formula != "" {
		return false, fmt.Errorf("%s must contain a stored value or be blank", address)
	}
	kind, kindErr := s.file.GetCellType(sheet, address)
	raw, err := s.file.GetCellValue(sheet, address, excelize.Options{RawCellValue: true})
	if kindErr == nil && err == nil {
		switch kind {
		case excelize.CellTypeSharedString, excelize.CellTypeInlineString:
			return raw != "", nil
		case excelize.CellTypeBool:
			if raw == "0" || raw == "1" {
				return true, nil
			}
		case excelize.CellTypeNumber, excelize.CellTypeUnset:
			if raw == "" {
				return false, nil
			}
			if number, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsInf(number, 0) && !math.IsNaN(number) {
				return true, nil
			}
		}
	}
	return false, fmt.Errorf("%s must contain saved text, a finite number, a boolean, or be blank", address)
}

func (s *Session) pivotSavedNumber(sheet, address string) (float64, error) {
	formula, err := s.file.GetCellFormula(sheet, address)
	if err != nil || formula != "" {
		return 0, fmt.Errorf("%s must contain a saved number", address)
	}
	raw, err := s.file.GetCellValue(sheet, address, excelize.Options{RawCellValue: true})
	kind, kindErr := s.file.GetCellType(sheet, address)
	number, parseErr := strconv.ParseFloat(raw, 64)
	if err != nil || kindErr != nil || (kind != excelize.CellTypeNumber && kind != excelize.CellTypeUnset) ||
		parseErr != nil || math.IsNaN(number) || math.IsInf(number, 0) || math.Abs(number) > 1e100 {
		return 0, fmt.Errorf("%s must contain a supported saved number", address)
	}
	return number, nil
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
		if relation.ID == entry.ID || (kind == "pivotTable" && relation.Type == entry.Type) {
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
					return insertPivotCacheEntry(data, start, reference)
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
				container := fmt.Appendf(nil, `<pivotCaches xmlns="%s">%s</pivotCaches>`, spreadsheetNamespace, reference)
				return replaceValidationBytes(data, insert, insert, container), nil
			}
			depth--
		}
	}
}

func insertPivotCacheEntry(data []byte, start int, reference []byte) ([]byte, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data[start:]))
	depth := 0
	for {
		position := start + int(decoder.InputOffset())
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		switch token.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			if depth == 1 {
				if bytes.HasPrefix(data[position:], []byte("</")) {
					return replaceValidationBytes(data, position, position, reference), nil
				}
				return nil, fmt.Errorf("native cache registry could not be extended")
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
	var source pivotTableSource
	if op.TableName != "" {
		source, err = s.resolvePivotTableSource(content, op.Sheet, op.TableName)
		if err != nil {
			return nil, err
		}
		op.Range, op.TableName = source.bounds, source.name
	}
	if err := s.validatePivot(op); err != nil {
		return nil, err
	}
	draft, err := s.readPivot(op)
	if err != nil {
		return nil, err
	}
	if op.TableName != "" {
		if !slices.Equal(draft.headers, source.headers) {
			return nil, fmt.Errorf("source table headers do not match its saved worksheet")
		}
	}
	draft.options.Name, err = availablePivotName(original)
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
	generated, generatedSheet, _, err := conditionalPackageParts(output.Bytes(), op.Pivot.OutputSheet)
	if err != nil {
		return nil, err
	}
	tablePath, err := singlePivotPart(generated, generatedSheet, "pivotTable")
	if err != nil || path.Dir(tablePath) != "xl/pivotTables" {
		return nil, fmt.Errorf("the generated pivot table location could not be verified")
	}
	cachePath, err := singlePivotPart(generated, tablePath, "pivotCacheDefinition")
	if err != nil || path.Dir(cachePath) != "xl/pivotCache" {
		return nil, fmt.Errorf("the generated pivot cache location could not be verified")
	}
	replacements := map[string][]byte{outputPart: out}
	additions := make(map[string][]byte)
	for _, name := range []string{cachePath, partRelationshipsPath(tablePath), tablePath} {
		if original[name] != nil {
			return nil, fmt.Errorf("the new pivot would replace an existing native part")
		}
		additions[name], err = readWorksheetForValidation(generated[name])
		if err != nil {
			return nil, err
		}
	}
	if op.TableName != "" {
		additions[cachePath], err = namePivotCacheSource(additions[cachePath], op.TableName)
		if err != nil {
			return nil, err
		}
	}
	additions[tablePath], err = withPivotLayoutMetadata(additions[tablePath], op.Pivot.Filter > 0)
	if err != nil {
		return nil, err
	}
	additions[tablePath], err = markPivot(additions[tablePath], additions[cachePath], out)
	if err != nil {
		return nil, err
	}

	id, err := attachPivotRelationship(original, generated, pivotWorkbookRels, "pivotCacheDefinition", strings.TrimPrefix(cachePath, "xl/"), replacements, additions)
	if err != nil {
		return nil, err
	}
	outputRels := partRelationshipsPath(outputPart)
	if _, err := attachPivotRelationship(original, generated, outputRels, "pivotTable", "../"+strings.TrimPrefix(tablePath, "xl/"), replacements, additions); err != nil {
		return nil, err
	}
	var table nativePivotReport
	if err := xml.Unmarshal(additions[tablePath], &table); err != nil || table.CacheID < 1 {
		return nil, fmt.Errorf("native pivot cache ID cannot be verified")
	}
	if err := checkPivotRegistry(generated, table.CacheID, cachePath); err != nil {
		return nil, err
	}
	book, err := readWorksheetForValidation(original[pivotWorkbookPath])
	if err != nil {
		return nil, err
	}
	cache := fmt.Appendf(nil, `<pivotCache xmlns="%s" xmlns:r="%s" cacheId="%d" r:id="%s"/>`,
		spreadsheetNamespace, officeRelNS, table.CacheID, id)
	replacements[pivotWorkbookPath], err = insertPivotCache(book, cache)
	if err != nil {
		return nil, err
	}
	types, err := readWorksheetForValidation(original["[Content_Types].xml"])
	if err != nil {
		return nil, err
	}
	if bytes.Contains(types, []byte(tablePath)) || bytes.Contains(types, []byte(cachePath)) {
		return nil, fmt.Errorf("existing pivot content type entries will not be replaced")
	}
	entries := fmt.Appendf(nil, `<Override xmlns="%s" PartName="/%s" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.pivotTable+xml"/><Override xmlns="%s" PartName="/%s" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.pivotCacheDefinition+xml"/>`,
		contentTypesNS, tablePath, contentTypesNS, cachePath)
	replacements["[Content_Types].xml"], err = appendPackageElement(types, contentTypesNS, "Types", entries)
	if err != nil {
		return nil, err
	}
	return patchZIPParts(content, replacements, additions)
}

func availablePivotName(parts map[string]*zip.File) (string, error) {
	names := make(map[string]bool)
	for filename := range parts {
		if path.Dir(filename) != "xl/pivotTables" || !strings.HasSuffix(filename, ".xml") {
			continue
		}
		table, err := readPackageXML[nativePivotReport](parts, filename)
		if err != nil {
			return "", err
		}
		names[strings.ToLower(table.Name)] = true
	}
	if !names["foloompivot"] {
		return "FoloomPivot", nil
	}
	for index := 2; ; index++ {
		name := fmt.Sprintf("FoloomPivot_%d", index)
		if !names[strings.ToLower(name)] {
			return name, nil
		}
	}
}
