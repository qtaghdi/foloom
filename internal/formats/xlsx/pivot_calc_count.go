package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Count writes the records part. Other local links to the same physical part
// make an otherwise valid cache unsafe to edit in place.
func checkCountRecordsOwner(parts map[string]*zip.File, cachePath, relationshipID, recordsPath string) error {
	expected := partRelationshipsPath(cachePath)
	problem := fmt.Errorf("the imported Count refresh requires exclusively linked local cache records")
	matches := 0
	for name := range parts {
		if path.Base(path.Dir(name)) != "_rels" || !strings.HasSuffix(name, ".rels") {
			continue
		}
		rels, err := readPackageXML[packageRelationships](parts, name)
		if err != nil {
			return err
		}
		owner := path.Join(path.Dir(path.Dir(name)), strings.TrimSuffix(path.Base(name), ".rels"))
		for _, rel := range rels.Items {
			target, decodeErr := url.PathUnescape(rel.Target)
			if decodeErr != nil {
				target = rel.Target
			}
			if rel.Mode == "External" || !strings.EqualFold(resolvePackageTarget(owner, target), recordsPath) {
				continue
			}
			if name != expected || rel.ID != relationshipID || rel.Type != officeRelNS+"/pivotCacheRecords" || (rel.Mode != "" && rel.Mode != "Internal") {
				return problem
			}
			matches++
		}
	}
	if matches != 1 {
		return problem
	}
	return nil
}

// Calc stores the supported Count data as text and a missing-value item.
func (s *Session) refreshCalcPivotCount(content []byte, existing ownedPivot, op Operation, layout calcReportLayout, cache calcCacheDefinition, recordsPath string, records []byte, oldIndexes []int) ([]byte, error) {
	items := cache.Fields[2].Shared.Items
	dictionary := make(map[string]int, len(items))
	problem := fmt.Errorf("the imported Count refresh requires existing text or blank cache items")
	for index, item := range items {
		if item.XMLName.Space != spreadsheetNamespace ||
			(item.XMLName.Local != "s" || item.Value == "") && (item.XMLName.Local != "m" || item.Value != "") {
			return nil, problem
		}
		if _, exists := dictionary[item.Value]; exists {
			return nil, problem
		}
		dictionary[item.Value] = index
	}
	col, row, _, _, _ := parseRange(op.Range)
	oldValues := make([]float64, len(oldIndexes))
	newIndexes := make([]int, len(oldIndexes))
	for i, previous := range oldIndexes {
		if items[previous].Value != "" {
			oldValues[i] = 1
		}
		address, _ := excelize.CoordinatesToCellName(col+2, row+i+1)
		kind, err := s.file.GetCellType(op.Sheet, address)
		raw, readErr := s.file.GetCellValue(op.Sheet, address, excelize.Options{RawCellValue: true})
		next, found := dictionary[raw]
		if err != nil || readErr != nil || !found || !calcCountStoredText(kind, raw) {
			return nil, problem
		}
		newIndexes[i] = next
	}
	changes, err := s.calcPivotReportChanges(op, layout, cache, oldValues)
	if err != nil {
		return nil, err
	}
	if slices.Equal(oldIndexes, newIndexes) {
		return content, nil
	}
	nextRecords, err := patchCalcCountIndexes(records, oldIndexes, newIndexes)
	if err != nil {
		return nil, err
	}
	replacements := map[string][]byte{recordsPath: nextRecords}
	if len(changes) != 0 {
		report, err := patchCalcCountReport(existing.sheet, changes)
		if err != nil {
			return nil, err
		}
		replacements[existing.sheetPath] = report
	}
	return replaceZIPParts(content, replacements)
}

func calcCountStoredText(kind excelize.CellType, value string) bool {
	switch kind {
	case excelize.CellTypeInlineString, excelize.CellTypeSharedString:
		return true
	case excelize.CellTypeNumber, excelize.CellTypeUnset:
		return value == ""
	default:
		return false
	}
}

var calcIndexedCountRecord = regexp.MustCompile(`<r><x v="[0-9]+"/><x v="[0-9]+"/><x v="([0-9]+)"/></r>`)

func patchCalcCountIndexes(data []byte, old, updated []int) ([]byte, error) {
	matches := calcIndexedCountRecord.FindAllSubmatchIndex(data, -1)
	problem := fmt.Errorf("the imported Count cache records could not be updated in place")
	if len(matches) != len(old) {
		return nil, problem
	}
	var splices []calcXMLSplice
	for row, record := range matches {
		start, end := record[2], record[3]
		if string(data[start:end]) != strconv.Itoa(old[row]) {
			return nil, problem
		}
		if old[row] != updated[row] {
			splices = append(splices, calcXMLSplice{start, end, strconv.Itoa(updated[row])})
		}
	}
	return applyCalcSplices(data, splices), nil
}

var calcCountCell = regexp.MustCompile(`^(<c r="[A-Z]+[0-9]+" s="[0-9]+")(?:/>| t="n"/>| t="n"><v>([0-9]+)</v></c>)$`)

// Only the existing styled Calc carriers are eligible. Retain the address and
// style bytes on transitions between an implicit blank and a stored number.
func patchCalcCountReport(data []byte, changes map[string]calcNumberChange) ([]byte, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var stack []xml.Name
	seen := make(map[string]bool, len(changes))
	var splices []calcXMLSplice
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
			if !calcReportCellPath(stack, false) {
				continue
			}
			address := ""
			for _, attr := range node.Attr {
				if attr.Name == (xml.Name{Local: "r"}) {
					address = attr.Value
				}
			}
			change, touched := changes[address]
			if !touched {
				continue
			}
			if err := decoder.Skip(); err != nil {
				return nil, err
			}
			stack = stack[:len(stack)-1]
			end := int(decoder.InputOffset())
			match := calcCountCell.FindSubmatch(data[start:end])
			if seen[address] || len(match) == 0 {
				return nil, fmt.Errorf("the imported Count report cell %s has an unsupported carrier", address)
			}
			original := ""
			if change.old != nil {
				original = strconv.FormatFloat(*change.old, 'g', -1, 64)
			}
			if string(match[2]) != original {
				return nil, fmt.Errorf("the imported Count report cell %s has an unexpected value", address)
			}
			updated := string(match[1]) + "/>"
			if change.updated != nil {
				updated = string(match[1]) + ` t="n"><v>` + strconv.FormatFloat(*change.updated, 'g', -1, 64) + "</v></c>"
			}
			seen[address] = true
			splices = append(splices, calcXMLSplice{start, end, updated})
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}
	}
	if len(seen) != len(changes) {
		return nil, fmt.Errorf("the imported Count report cells are missing")
	}
	return applyCalcSplices(data, splices), nil
}
