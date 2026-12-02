package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Other local links to the same physical part make an otherwise valid
// Calc cache unsafe to edit in place.
type calcPivotPartReference struct {
	relsPart string
	id       string
	kind     string
	mode     string
}

func calcPivotPartReferences(parts map[string]*zip.File, targetPart string) ([]calcPivotPartReference, error) {
	var references []calcPivotPartReference
	for name := range parts {
		if path.Base(path.Dir(name)) != "_rels" || !strings.HasSuffix(name, ".rels") {
			continue
		}
		rels, err := readPackageXML[packageRelationships](parts, name)
		if err != nil {
			return nil, err
		}
		owner := path.Join(path.Dir(path.Dir(name)), strings.TrimSuffix(path.Base(name), ".rels"))
		for _, rel := range rels.Items {
			target, decodeErr := url.PathUnescape(rel.Target)
			if decodeErr != nil {
				target = rel.Target
			}
			if rel.Mode == "External" || !strings.EqualFold(resolvePackageTarget(owner, target), targetPart) {
				continue
			}
			references = append(references, calcPivotPartReference{name, rel.ID, rel.Type, rel.Mode})
		}
	}
	return references, nil
}

func checkCalcRecordsOwner(parts map[string]*zip.File, cachePath, relationshipID, recordsPath string) error {
	references, err := calcPivotPartReferences(parts, recordsPath)
	if err != nil {
		return err
	}
	if len(references) == 1 {
		ref := references[0]
		if ref.relsPart == partRelationshipsPath(cachePath) && ref.id == relationshipID &&
			ref.kind == officeRelNS+"/pivotCacheRecords" && (ref.mode == "" || ref.mode == "Internal") {
			return nil
		}
	}
	return fmt.Errorf("the imported pivot refresh requires exclusively linked local cache records")
}

func checkCalcDefinitionOwners(parts map[string]*zip.File, existing ownedPivot) error {
	references, err := calcPivotPartReferences(parts, existing.cachePath)
	if err != nil {
		return err
	}
	problem := fmt.Errorf("the imported pivot refresh requires an exclusively linked local cache definition")
	if len(references) != 2 {
		return problem
	}
	owners := map[string]bool{pivotWorkbookRels: false, partRelationshipsPath(existing.tablePath): false}
	for _, ref := range references {
		seen, known := owners[ref.relsPart]
		if !known || seen || ref.kind != officeRelNS+"/pivotCacheDefinition" || (ref.mode != "" && ref.mode != "Internal") {
			return problem
		}
		owners[ref.relsPart] = true
	}
	return nil
}

// A cache can contain both a numeric value and text with the same spelling.
type calcCountItem struct {
	kind   string
	text   string
	number float64
}

func parseCalcCountItem(kind, raw string) (calcCountItem, bool) {
	switch kind {
	case "s":
		return calcCountItem{kind: kind, text: raw}, raw != ""
	case "n":
		number, err := strconv.ParseFloat(raw, 64)
		return calcCountItem{kind: kind, number: number}, err == nil && !math.IsNaN(number) && !math.IsInf(number, 0)
	case "m":
		return calcCountItem{kind: kind}, raw == ""
	default:
		return calcCountItem{}, false
	}
}

func (s *Session) refreshCalcPivotCount(content []byte, parts map[string]*zip.File, existing ownedPivot, op Operation, layout calcReportLayout, cache calcCacheDefinition, recordsPath string, records []byte, oldIndexes []int) ([]byte, error) {
	valueField := op.Pivot.Values - 1
	items := cache.Fields[valueField].Shared.Items
	dictionary := make(map[calcCountItem]int, len(items))
	typedItems := make([]calcCountItem, 0, len(items))
	families := make(map[string]bool, 3)
	problem := fmt.Errorf("the imported Count refresh requires supported text, numeric, or blank items")
	for index, item := range items {
		key, valid := parseCalcCountItem(item.XMLName.Local, item.Value)
		if item.XMLName.Space != spreadsheetNamespace || !valid {
			return nil, problem
		}
		if _, exists := dictionary[key]; exists {
			return nil, problem
		}
		dictionary[key] = index
		typedItems = append(typedItems, key)
		families[key.kind] = true
	}
	col, row, _, _, _ := parseRange(op.Range)
	oldValues := make([]float64, len(oldIndexes))
	newIndexes := make([]int, len(oldIndexes))
	var added []calcCountItem
	for i, previous := range oldIndexes {
		if items[previous].XMLName.Local != "m" {
			oldValues[i] = 1
		}
		address, _ := excelize.CoordinatesToCellName(col+valueField, row+i+1)
		kind, err := s.file.GetCellType(op.Sheet, address)
		raw, readErr := s.file.GetCellValue(op.Sheet, address, excelize.Options{RawCellValue: true})
		key, valid := calcCountWorksheetItem(kind, raw)
		next, found := dictionary[key]
		if err != nil || readErr != nil || !valid {
			return nil, problem
		}
		if !found {
			if !families[key.kind] || !key.canAppend() || len(dictionary) >= 500 || len(layout.Fields[valueField].Items) != 0 {
				return nil, problem
			}
			next = len(dictionary)
			dictionary[key] = next
			added = append(added, key)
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
	nextRecords, err := patchCalcValueIndexes(records, valueField, len(cache.Fields), oldIndexes, newIndexes)
	if err != nil {
		return nil, err
	}
	replacements := map[string][]byte{recordsPath: nextRecords}
	if len(added) != 0 {
		if err := checkCalcDefinitionOwners(parts, existing); err != nil {
			return nil, err
		}
		nextCache, err := patchCalcCountDictionary(existing.cache, valueField, typedItems, added)
		if err != nil {
			return nil, err
		}
		replacements[existing.cachePath] = nextCache
	}
	if len(changes) != 0 {
		report, err := patchCalcCountReport(existing.sheet, changes)
		if err != nil {
			return nil, err
		}
		replacements[existing.sheetPath] = report
	}
	return replaceZIPParts(content, replacements)
}

func calcCountWorksheetItem(kind excelize.CellType, raw string) (calcCountItem, bool) {
	switch kind {
	case excelize.CellTypeInlineString, excelize.CellTypeSharedString:
		if raw != "" {
			return parseCalcCountItem("s", raw)
		}
	case excelize.CellTypeNumber, excelize.CellTypeUnset:
		if raw != "" {
			return parseCalcCountItem("n", raw)
		}
	default:
		return calcCountItem{}, false
	}
	return parseCalcCountItem("m", "")
}

var calcIndexedValueRecord = regexp.MustCompile(`<r>(?:<x v="[0-9]+"/>)+</r>`)
var calcIndexedRecordValue = regexp.MustCompile(`<x v="([0-9]+)"/>`)

func patchCalcValueIndexes(data []byte, field, width int, old, updated []int) ([]byte, error) {
	matches := calcIndexedValueRecord.FindAllIndex(data, -1)
	problem := fmt.Errorf("the imported pivot cache records could not be updated in place")
	if len(matches) != len(old) {
		return nil, problem
	}
	var splices []calcXMLSplice
	for row, record := range matches {
		fields := calcIndexedRecordValue.FindAllSubmatchIndex(data[record[0]:record[1]], -1)
		if len(fields) != width {
			return nil, problem
		}
		start, end := record[0]+fields[field][2], record[0]+fields[field][3]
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
