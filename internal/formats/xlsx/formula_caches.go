package xlsx

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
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
