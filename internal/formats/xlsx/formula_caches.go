package xlsx

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
)

const spreadsheetNamespace = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
const strictSpreadsheetNamespace = "http://purl.oclc.org/ooxml/spreadsheetml/main"

// Preserve unrelated XML and clear only materialized worksheet-formula values.
// Names and indirect references can depend on inputs on any worksheet.
func clearFormulaCaches(content []byte) ([]byte, bool, error) {
	worksheets, err := worksheetParts(content)
	if err != nil {
		return nil, false, fmt.Errorf("read worksheets to clear formula caches: %w", err)
	}
	changes := make(map[string][]byte)
	for name, worksheet := range worksheets {
		spans, err := formulaCacheSpans(worksheet)
		if err != nil {
			return nil, false, fmt.Errorf("inspect formula caches in %s: %w", name, err)
		}
		if len(spans) == 0 {
			continue
		}
		before := int64(0)
		var updated bytes.Buffer
		for _, span := range spans {
			updated.Write(worksheet[before:span.start])
			before = span.end
		}
		updated.Write(worksheet[before:])
		changes[name] = updated.Bytes()
	}
	if len(changes) == 0 {
		return content, false, nil
	}
	updated, err := replaceZIPParts(content, changes)
	if err != nil {
		return nil, false, fmt.Errorf("write worksheets without old formula caches: %w", err)
	}
	return updated, true, nil
}

type formulaCacheSpan struct{ start, end int64 }

func formulaCacheSpans(worksheet []byte) ([]formulaCacheSpan, error) {
	if !worksheetFormulaElement.Match(worksheet) {
		return nil, nil
	}
	decoder := xml.NewDecoder(bytes.NewReader(worksheet))
	spans := make([]formulaCacheSpan, 0)
	depth := 0
	cellDepth := -1
	startValue := int64(-1)
	cache := formulaCacheSpan{}
	hasFormula := false
	var cellSpace string
	for {
		offset := decoder.InputOffset()
		token, err := decoder.Token()
		if err == io.EOF {
			return spans, nil
		}
		if err != nil {
			return nil, err
		}
		switch node := token.(type) {
		case xml.StartElement:
			depth++
			if cellDepth < 0 && node.Name.Local == "c" &&
				(node.Name.Space == spreadsheetNamespace || node.Name.Space == strictSpreadsheetNamespace) {
				cellDepth, cellSpace = depth, node.Name.Space
				cache, hasFormula = formulaCacheSpan{}, false
			}
			if depth == cellDepth+1 && cellDepth >= 0 && node.Name.Space == cellSpace {
				switch node.Name.Local {
				case "f":
					hasFormula = true
				case "v":
					startValue = offset
				}
			}
		case xml.EndElement:
			if depth == cellDepth+1 && startValue >= 0 && node.Name.Local == "v" && node.Name.Space == cellSpace {
				cache = formulaCacheSpan{startValue, decoder.InputOffset()}
				startValue = -1
			}
			if depth == cellDepth {
				if hasFormula && cache.end > cache.start {
					spans = append(spans, cache)
				}
				cellDepth = -1
			}
			depth--
		}
	}
}

var rawRecalcProperties = regexp.MustCompile(`\s(?:fullCalcOnLoad|calcOnSave|forceFullCalc|calcCompleted)\s*=\s*(?:"[^"]*"|'[^']*')`)

// Preserve all workbook XML outside the properties used to request native
// recalculation after direct package edits that change cell values.
func requestPackageRecalculation(content []byte, sheet string) ([]byte, error) {
	parts, _, _, err := conditionalPackageParts(content, sheet)
	if err != nil {
		return nil, err
	}
	const workbook = "xl/workbook.xml"
	source, err := readWorksheetForValidation(parts[workbook])
	if err != nil {
		return nil, err
	}
	reader := xml.NewDecoder(bytes.NewReader(source))
	depth, insertion := 0, -1
	recalc := []byte(` fullCalcOnLoad="1" calcOnSave="1" forceFullCalc="1" calcCompleted="0"`)
	for {
		start := int(reader.InputOffset())
		token, err := reader.Token()
		if err != nil {
			return nil, err
		}
		switch node := token.(type) {
		case xml.StartElement:
			depth++
			if depth != 2 || node.Name.Space != spreadsheetNamespace {
				continue
			}
			if node.Name.Local == "calcPr" {
				end := int(reader.InputOffset())
				tag := rawRecalcProperties.ReplaceAll(source[start:end], nil)
				close := len(tag) - 1
				if tag[close-1] == '/' {
					close--
				}
				next := replaceValidationBytes(tag, close, close, recalc)
				return replaceZIPParts(content, map[string][]byte{workbook: replaceValidationBytes(source, start, end, next)})
			}
			switch node.Name.Local {
			case "oleSize", "customWorkbookViews", "pivotCaches", "smartTagPr", "smartTagTypes", "webPublishing", "fileRecoveryPr", "webPublishObjects", "extLst":
				if insertion < 0 {
					insertion = start
				}
			}
		case xml.EndElement:
			if depth == 1 {
				if insertion < 0 {
					insertion = start
				}
				tag := fmt.Appendf(nil, `<calcPr xmlns="%s"%s/>`, spreadsheetNamespace, recalc)
				return replaceZIPParts(content, map[string][]byte{workbook: replaceValidationBytes(source, insertion, insertion, tag)})
			}
			depth--
		}
	}
}
