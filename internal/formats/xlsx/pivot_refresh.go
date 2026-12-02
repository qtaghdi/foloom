package xlsx

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/xuri/excelize/v2"
)

const pivotReportTagPrefix = "FoloomPivotV1:"

var errUnmarkedPivot = errors.New("the report is not marked as created by Foloom")

var pivotRootTag = regexp.MustCompile(`[\t\r\n ]tag="FoloomPivotV1:[0-9a-f]{64}"`)
var pivotName = regexp.MustCompile(`^FoloomPivot(_[0-9]+)?$`)
var pivotCacheIDAttr = regexp.MustCompile(`[\t\r\n ]cacheId="[0-9]+"`)
var pivotRangeAttr = regexp.MustCompile(`[\t\r\n ]ref="[A-Z0-9:]+"`)

type nativePivotField struct {
	Index int `xml:"x,attr"`
}

type nativePivotReport struct {
	XMLName xml.Name           `xml:"http://schemas.openxmlformats.org/spreadsheetml/2006/main pivotTableDefinition"`
	Name    string             `xml:"name,attr"`
	Tag     string             `xml:"tag,attr"`
	CacheID int                `xml:"cacheId,attr"`
	Rows    []nativePivotField `xml:"rowFields>field"`
	Columns []nativePivotField `xml:"colFields>field"`
	Values  []struct {
		Index     int    `xml:"fld,attr"`
		Aggregate string `xml:"subtotal,attr"`
	} `xml:"dataFields>dataField"`
	Filter []struct {
		Index int `xml:"fld,attr"`
	} `xml:"pageFields>pageField"`
}

type nativePivotSource struct {
	XMLName xml.Name `xml:"http://schemas.openxmlformats.org/spreadsheetml/2006/main pivotCacheDefinition"`
	Saved   bool     `xml:"saveData,attr"`
	Refresh bool     `xml:"refreshOnLoad,attr"`
	Cache   struct {
		Type      string `xml:"type,attr"`
		Worksheet struct {
			Sheet string `xml:"sheet,attr"`
			Range string `xml:"ref,attr"`
			Name  string `xml:"name,attr"`
		} `xml:"worksheetSource"`
	} `xml:"cacheSource"`
	Fields []struct {
		Name string `xml:"name,attr"`
	} `xml:"cacheFields>cacheField"`
}

func isPivotOperation(kind string) bool {
	return kind == "create_pivot" || kind == "refresh_pivot" || kind == "configure_pivot"
}

func singlePivotPart(parts map[string]*zip.File, owner, kind string) (string, error) {
	rels, err := readPackageXML[packageRelationships](parts, partRelationshipsPath(owner))
	if err != nil {
		return "", err
	}
	match := ""
	for _, rel := range rels.Items {
		if rel.Type == officeRelNS+"/"+kind {
			if match != "" {
				return "", fmt.Errorf("the pivot package has ambiguous %s relationships", kind)
			}
			match = rel.ID
		}
	}
	if match == "" {
		return "", fmt.Errorf("the selected sheet does not contain a supported Foloom pivot")
	}
	found, err := localPartReference(parts, owner, match, kind)
	if err != nil {
		return "", fmt.Errorf("the selected sheet does not contain a supported Foloom pivot")
	}
	return found, nil
}

// reportWorksheetData normalizes XML tokens so normal source-cell saves need
// not preserve incidental whitespace or namespace prefixes on the report sheet.
func reportWorksheetData(data []byte) ([]byte, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	var result bytes.Buffer
	depth, sheetDataDepth := 0, -1
	found := false
	for {
		token, err := d.Token()
		if err == io.EOF {
			if !found || sheetDataDepth >= 0 {
				return nil, fmt.Errorf("the pivot report has no worksheet data")
			}
			return result.Bytes(), nil
		}
		if err != nil {
			return nil, err
		}
		switch node := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 2 && node.Name == (xml.Name{Space: spreadsheetNamespace, Local: "sheetData"}) {
				if found {
					return nil, fmt.Errorf("the pivot worksheet has duplicate data sections")
				}
				sheetDataDepth, found = depth, true
			}
			if sheetDataDepth >= 0 {
				attrs := make([]string, 0, len(node.Attr))
				for _, attr := range node.Attr {
					if !isXMLNamespaceAttribute(attr) {
						attrs = append(attrs, fmt.Sprintf("%q %q %q", attr.Name.Space, attr.Name.Local, attr.Value))
					}
				}
				slices.Sort(attrs)
				fmt.Fprintf(&result, "+%q %q %q\n", node.Name.Space, node.Name.Local, attrs)
			}
		case xml.EndElement:
			if sheetDataDepth >= 0 {
				fmt.Fprintf(&result, "-%q %q\n", node.Name.Space, node.Name.Local)
			}
			if depth == sheetDataDepth {
				sheetDataDepth = -1
			}
			depth--
		case xml.CharData:
			if sheetDataDepth >= 0 && (depth >= sheetDataDepth+3 || len(bytes.TrimSpace(node)) > 0) {
				fmt.Fprintf(&result, "=%q\n", node)
			}
		case xml.Comment, xml.ProcInst, xml.Directive:
			if sheetDataDepth >= 0 {
				return nil, fmt.Errorf("the pivot report contains unexpected worksheet data")
			}
		}
	}
}

func pivotStartElement(data []byte, name string, atDepth int) (int, int, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	matchStart, matchEnd, depth := -1, -1, 0
	for {
		start := int(d.InputOffset())
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, 0, err
		}
		switch elem := token.(type) {
		case xml.StartElement:
			depth++
			if depth == atDepth && elem.Name == (xml.Name{Space: spreadsheetNamespace, Local: name}) {
				if matchStart >= 0 {
					return 0, 0, fmt.Errorf("ambiguous pivot package metadata")
				}
				matchStart, matchEnd = start, int(d.InputOffset())
			}
		case xml.EndElement:
			depth--
		}
	}
	if matchStart < 0 {
		return 0, 0, fmt.Errorf("required pivot package metadata is missing")
	}
	return matchStart, matchEnd, nil
}

func withPivotLayoutMetadata(table []byte, filtered bool) ([]byte, error) {
	start, end, err := pivotStartElement(table, "location", 2)
	if err != nil {
		return nil, err
	}
	opening := table[start:end]
	const defaultRow = ` firstDataRow="1"`
	if bytes.Count(opening, []byte(defaultRow)) != 1 {
		return nil, fmt.Errorf("the generated pivot header layout could not be verified")
	}
	updated := bytes.Replace(opening, []byte(defaultRow), []byte(` firstDataRow="2"`), 1)
	if filtered {
		ending := len(updated) - 1
		if updated[ending-1] == '/' {
			ending--
		}
		updated = replaceValidationBytes(updated, ending, ending, []byte(` rowPageCount="1" colPageCount="1"`))
	}
	return replaceValidationBytes(table, start, end, updated), nil
}

func untaggedPivot(table []byte) ([]byte, string, error) {
	start, end, err := pivotStartElement(table, "pivotTableDefinition", 1)
	if err != nil {
		return nil, "", err
	}
	var definition nativePivotReport
	if err := xml.Unmarshal(table, &definition); err != nil {
		return nil, "", err
	}
	if definition.Tag == "" {
		return table, "", nil
	}
	at := pivotRootTag.FindAllIndex(table[start:end], -1)
	if len(at) != 1 || !strings.HasPrefix(definition.Tag, pivotReportTagPrefix) {
		return nil, "", fmt.Errorf("the pivot's ownership tag is not supported")
	}
	return replaceValidationBytes(table, start+at[0][0], start+at[0][1], nil), definition.Tag, nil
}

func pivotDigest(table, cache, reportSheet []byte) (string, error) {
	report, err := reportWorksheetData(reportSheet)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	for _, part := range [][]byte{table, cache, report} {
		_, _ = hash.Write(part)
		_, _ = hash.Write([]byte{0})
	}
	return pivotReportTagPrefix + hex.EncodeToString(hash.Sum(nil)), nil
}

func markPivot(table, cache, reportSheet []byte) ([]byte, error) {
	tag, err := pivotDigest(table, cache, reportSheet)
	if err != nil {
		return nil, err
	}
	_, end, err := pivotStartElement(table, "pivotTableDefinition", 1)
	if err != nil {
		return nil, err
	}
	return replaceValidationBytes(table, end-1, end-1, []byte(` tag="`+tag+`"`)), nil
}

func pivotSourceOperation(table, cache []byte, output string) (Operation, []string, error) {
	var report nativePivotReport
	var source nativePivotSource
	if err := xml.Unmarshal(table, &report); err != nil {
		return Operation{}, nil, err
	}
	if err := xml.Unmarshal(cache, &source); err != nil {
		return Operation{}, nil, err
	}
	if !pivotName.MatchString(report.Name) || report.CacheID < 1 || len(report.Rows) != 1 || len(report.Columns) != 1 ||
		len(report.Values) != 1 || len(report.Filter) > 1 || source.Cache.Type != "worksheet" || source.Saved || !source.Refresh {
		return Operation{}, nil, fmt.Errorf("the native pivot has an unsupported layout or cache")
	}
	spec := &PivotSpec{OutputSheet: output, Rows: report.Rows[0].Index + 1, Columns: report.Columns[0].Index + 1,
		Values: report.Values[0].Index + 1, Aggregate: report.Values[0].Aggregate}
	if len(report.Filter) == 1 {
		spec.Filter = report.Filter[0].Index + 1
	}
	headers := make([]string, len(source.Fields))
	for i, field := range source.Fields {
		headers[i] = field.Name
	}
	return Operation{Type: "create_pivot", Sheet: source.Cache.Worksheet.Sheet, Range: source.Cache.Worksheet.Range, TableName: source.Cache.Worksheet.Name, Pivot: spec}, headers, nil
}

func checkPivotRegistry(parts map[string]*zip.File, cacheID int, cachePath string) error {
	registry, err := readPackageXML[struct {
		Caches []struct {
			ID           int    `xml:"cacheId,attr"`
			Relationship string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"pivotCaches>pivotCache"`
	}](parts, pivotWorkbookPath)
	if err != nil {
		return err
	}
	rels, err := readPackageXML[packageRelationships](parts, pivotWorkbookRels)
	if err != nil {
		return err
	}
	relation := ""
	for _, rel := range rels.Items {
		if rel.Type == officeRelNS+"/pivotCacheDefinition" && rel.Mode != "External" && resolvePackageTarget(pivotWorkbookPath, rel.Target) == cachePath {
			if relation != "" {
				return fmt.Errorf("the workbook pivot cache has multiple relationships")
			}
			relation = rel.ID
		}
	}
	bound, err := localPartReference(parts, pivotWorkbookPath, relation, "pivotCacheDefinition")
	if err != nil || bound != cachePath {
		return fmt.Errorf("the workbook pivot cache registration has changed")
	}
	matched := false
	for _, cache := range registry.Caches {
		if cache.ID == cacheID {
			if matched || cache.Relationship != relation {
				return fmt.Errorf("the workbook pivot cache registration has changed")
			}
			matched = true
		} else if cache.Relationship == relation {
			return fmt.Errorf("the workbook pivot cache is shared by other registrations")
		}
	}
	if !matched {
		return fmt.Errorf("the workbook pivot cache registration is missing")
	}
	return nil
}

type PivotReport struct {
	ID          string    `json:"id"`
	Revision    uint64    `json:"revision"`
	SourceSheet string    `json:"sourceSheet"`
	SourceRange string    `json:"sourceRange"`
	SourceTable string    `json:"sourceTable,omitempty"`
	Fields      []string  `json:"fields"`
	Pivot       PivotSpec `json:"pivot"`
}

type ownedPivot struct {
	operation                       Operation
	headers                         []string
	sheetPath, tablePath, cachePath string
	table, rawTable, cache, sheet   []byte
}

func (s *Session) ReadPivot(output string) (PivotReport, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	content, err := s.readCurrentLocked()
	if err != nil {
		return PivotReport{}, err
	}
	existing, err := s.readOwnedPivot(content, output)
	if err != nil {
		return PivotReport{}, err
	}
	return PivotReport{ID: s.id, Revision: s.revision, SourceSheet: existing.operation.Sheet, SourceRange: existing.operation.Range,
		SourceTable: existing.operation.TableName, Fields: existing.headers, Pivot: *existing.operation.Pivot}, nil
}

func (s *Session) readOwnedPivot(content []byte, output string) (ownedPivot, error) {
	parts, sheetPath, _, err := conditionalPackageParts(content, output)
	if err != nil {
		return ownedPivot{}, err
	}
	if path.Dir(sheetPath) != "xl/worksheets" {
		return ownedPivot{}, fmt.Errorf("the report needs a standard worksheet part")
	}
	tablePath, err := singlePivotPart(parts, sheetPath, "pivotTable")
	if err != nil || path.Dir(tablePath) != "xl/pivotTables" {
		return ownedPivot{}, fmt.Errorf("the selected sheet does not contain a supported Foloom pivot")
	}
	if err := independentDrawingReference(parts, tablePath, "xl/worksheets", "pivotTable"); err != nil {
		return ownedPivot{}, err
	}
	cachePath, err := singlePivotPart(parts, tablePath, "pivotCacheDefinition")
	if err != nil || path.Dir(cachePath) != "xl/pivotCache" {
		return ownedPivot{}, fmt.Errorf("the pivot cache location could not be verified")
	}
	if err := independentDrawingReference(parts, cachePath, "xl/pivotTables", "pivotCacheDefinition"); err != nil {
		return ownedPivot{}, err
	}
	table, err := readWorksheetForValidation(parts[tablePath])
	if err != nil {
		return ownedPivot{}, err
	}
	var definition nativePivotReport
	if err := xml.Unmarshal(table, &definition); err != nil {
		return ownedPivot{}, err
	}
	if err := checkPivotRegistry(parts, definition.CacheID, cachePath); err != nil {
		return ownedPivot{}, err
	}
	for name := range parts {
		if name == tablePath || path.Dir(name) != "xl/pivotTables" || path.Ext(name) != ".xml" {
			continue
		}
		other, err := readPackageXML[nativePivotReport](parts, name)
		if err != nil {
			return ownedPivot{}, err
		}
		if other.CacheID == definition.CacheID {
			return ownedPivot{}, fmt.Errorf("the workbook pivot cache ID is shared by another report")
		}
	}
	cache, err := readWorksheetForValidation(parts[cachePath])
	if err != nil {
		return ownedPivot{}, err
	}
	sheet, err := readWorksheetForValidation(parts[sheetPath])
	if err != nil {
		return ownedPivot{}, err
	}
	rawTable, savedTag, err := untaggedPivot(table)
	if err != nil {
		return ownedPivot{}, err
	}
	if savedTag == "" {
		return ownedPivot{sheetPath: sheetPath, tablePath: tablePath, cachePath: cachePath, table: table, cache: cache, sheet: sheet}, errUnmarkedPivot
	}
	currentTag, err := pivotDigest(rawTable, cache, sheet)
	if err != nil {
		return ownedPivot{}, err
	}
	if currentTag != savedTag {
		return ownedPivot{}, fmt.Errorf("the report cells, layout or cache were edited outside Foloom's pivot controls")
	}
	op, savedHeaders, err := pivotSourceOperation(table, cache, output)
	if err != nil {
		return ownedPivot{}, err
	}
	if op.TableName != "" {
		source, err := s.resolvePivotTableSource(content, op.Sheet, op.TableName)
		if err != nil {
			return ownedPivot{}, err
		}
		if !slices.Equal(savedHeaders, source.headers) {
			return ownedPivot{}, fmt.Errorf("the original pivot table headers have changed")
		}
		op.Sheet, op.Range = source.sheet, source.bounds
	}
	if !s.hasSheet(op.Sheet) {
		return ownedPivot{}, fmt.Errorf("the original pivot source sheet is unavailable")
	}
	if err := s.validatePivot(op); err != nil {
		return ownedPivot{}, err
	}
	return ownedPivot{operation: op, headers: savedHeaders, sheetPath: sheetPath, tablePath: tablePath,
		table: table, rawTable: rawTable, cache: cache, sheet: sheet}, nil
}

func (s *Session) updateNativePivot(content []byte, output string, configure *PivotSpec) ([]byte, error) {
	existing, err := s.readOwnedPivot(content, output)
	if errors.Is(err, errUnmarkedPivot) && configure == nil {
		return s.refreshCalcPivotValues(content, output, existing)
	}
	if err != nil {
		return nil, err
	}
	op := existing.operation
	changed := false
	if configure != nil {
		updated := *configure
		updated.OutputSheet = output
		changed = updated != *op.Pivot
		op.Pivot = &updated
		if err := s.validatePivot(op); err != nil {
			return nil, err
		}
	}
	draft, err := s.readPivot(op)
	if err != nil {
		return nil, err
	}
	if !slices.Equal(draft.headers, existing.headers) {
		return nil, fmt.Errorf("the original pivot source headers have changed")
	}
	report, err := renderPivotReportSheet(existing.sheet, draft.report, false)
	if err != nil {
		return nil, err
	}
	rawTable := existing.rawTable
	if changed {
		rawTable, err = generatePivotLayout(draft, existing.rawTable, op.Pivot.Filter > 0)
	} else {
		rawTable, err = resizePivotLayout(rawTable, draft.options.PivotTableRange)
	}
	if err != nil {
		return nil, err
	}
	updated, err := markPivot(rawTable, existing.cache, report)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(existing.table, updated) && bytes.Equal(existing.sheet, report) {
		return content, nil
	}
	return replaceZIPParts(content, map[string][]byte{existing.sheetPath: report, existing.tablePath: updated})
}

func resizePivotLayout(rawTable []byte, reportRange string) ([]byte, error) {
	start, end, err := pivotStartElement(rawTable, "location", 2)
	if err != nil {
		return nil, err
	}
	current := pivotRangeAttr.FindAllIndex(rawTable[start:end], -1)
	if len(current) != 1 {
		return nil, fmt.Errorf("the old pivot report location could not be verified")
	}
	_, location, ok := strings.Cut(reportRange, "!")
	if !ok {
		return nil, fmt.Errorf("the new pivot report location could not be verified")
	}
	return replaceValidationBytes(rawTable, start+current[0][0], start+current[0][1], []byte(` ref="`+location+`"`)), nil
}

func generatePivotLayout(draft pivotDraft, previous []byte, filtered bool) ([]byte, error) {
	// The generator only needs source headings for unfiltered field definitions.
	// The actual workbook cache, relationship and source reference remain in place.
	_, location, ok := strings.Cut(draft.options.PivotTableRange, "!")
	if !ok {
		return nil, fmt.Errorf("the new pivot report location could not be verified")
	}
	var old nativePivotReport
	if err := xml.Unmarshal(previous, &old); err != nil {
		return nil, err
	}
	draft.options.Name = old.Name
	scratch := excelize.NewFile()
	defer scratch.Close()
	if _, err := scratch.NewSheet("Report"); err != nil {
		return nil, err
	}
	header := make([]any, len(draft.headers))
	for i, field := range draft.headers {
		header[i] = field
	}
	if err := scratch.SetSheetRow("Sheet1", "A1", &header); err != nil {
		return nil, err
	}
	lastCol, _ := excelize.ColumnNumberToName(len(header))
	draft.options.DataRange = "Sheet1!A1:" + lastCol + "2"
	draft.options.PivotTableRange = "Report!" + location
	if err := scratch.AddPivotTable(&draft.options); err != nil {
		return nil, err
	}
	buffer, err := scratch.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	parts, _, _, err := conditionalPackageParts(buffer.Bytes(), "Report")
	if err != nil {
		return nil, err
	}
	layout, err := readWorksheetForValidation(parts[pivotTablePath])
	if err != nil {
		return nil, err
	}
	start, end, err := pivotStartElement(layout, "pivotTableDefinition", 1)
	if err != nil {
		return nil, err
	}
	matches := pivotCacheIDAttr.FindAllIndex(layout[start:end], -1)
	if len(matches) != 1 {
		return nil, fmt.Errorf("the generated pivot cache ID could not be verified")
	}
	id := fmt.Appendf(nil, ` cacheId="%d"`, old.CacheID)
	layout = replaceValidationBytes(layout, start+matches[0][0], start+matches[0][1], id)
	return withPivotLayoutMetadata(layout, filtered)
}
