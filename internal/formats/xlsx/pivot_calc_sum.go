package xlsx

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/xuri/excelize/v2"
)

func (s *Session) refreshCalcPivotSum(content []byte, parts map[string]*zip.File, existing ownedPivot, op Operation, layout calcReportLayout, cache calcCacheDefinition, recordsPath string, records []byte, oldIndexes []int) ([]byte, error) {
	valueField := op.Pivot.Values - 1
	items := cache.Fields[valueField].Shared.Items
	problem := fmt.Errorf("the imported Sum pivot requires a unique saved numeric dictionary")
	if len(items) == 0 || len(items) > 500 {
		return nil, problem
	}
	initial := make([]float64, len(items))
	seen := make(map[float64]bool, len(items))
	for i, item := range items {
		value, err := strconv.ParseFloat(item.Value, 64)
		if item.XMLName != (xml.Name{Space: spreadsheetNamespace, Local: "n"}) ||
			err != nil || math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 1e100 || seen[value] {
			return nil, problem
		}
		initial[i], seen[value] = value, true
	}
	col, row, _, _, _ := parseRange(op.Range)
	previousRows := make([]float64, len(oldIndexes))
	currentRows := make([]float64, len(oldIndexes))
	for i, index := range oldIndexes {
		previousRows[i] = initial[index]
		address, _ := excelize.CoordinatesToCellName(col+valueField, row+i+1)
		value, err := s.pivotSavedNumber(op.Sheet, address)
		if err != nil {
			return nil, err
		}
		currentRows[i] = value
	}
	changes, err := s.calcPivotReportChanges(op, layout, cache, previousRows)
	if err != nil {
		return nil, err
	}
	if slices.Equal(previousRows, currentRows) {
		return content, nil
	}

	next, fitsExisting := replaceCalcSumValues(initial, oldIndexes, currentRows)
	nextIndexes := oldIndexes
	if !fitsExisting {
		// A value-item list can refer to indexes outside the cache records.
		if len(layout.Fields[valueField].Items) != 0 {
			return nil, fmt.Errorf("the imported Sum pivot must use the changed field only for values")
		}
		next, nextIndexes = remapCalcSumValues(initial, currentRows)
		if len(next) > 500 {
			return nil, problem
		}
	}
	if err := checkCalcDefinitionOwners(parts, existing); err != nil {
		return nil, err
	}

	replacements := make(map[string][]byte)
	if !slices.Equal(oldIndexes, nextIndexes) {
		if err := checkCalcRecordsOwner(parts, existing.cachePath, cache.RecordsID, recordsPath); err != nil {
			return nil, err
		}
		newRecords, err := patchCalcValueIndexes(records, valueField, len(cache.Fields), oldIndexes, nextIndexes)
		if err != nil {
			return nil, err
		}
		replacements[recordsPath] = newRecords
	}
	if !slices.Equal(initial, next) {
		newCache, err := patchCalcSharedNumbers(existing.cache, valueField, initial, next)
		if err != nil {
			return nil, err
		}
		replacements[existing.cachePath] = newCache
	}
	if len(changes) > 0 {
		newReport, err := patchCalcReportNumbers(existing.sheet, changes)
		if err != nil {
			return nil, err
		}
		replacements[existing.sheetPath] = newReport
	}
	return replaceZIPParts(content, replacements)
}

// When every old index can hold one unique replacement, leave all record
// indexes untouched.
func replaceCalcSumValues(initial []float64, indexes []int, rows []float64) ([]float64, bool) {
	next := make([]float64, len(initial))
	assigned := make([]bool, len(initial))
	used := make(map[float64]bool, len(initial))
	for row, index := range indexes {
		value := rows[row]
		if assigned[index] {
			if next[index] != value {
				return nil, false
			}
			continue
		}
		if used[value] {
			return nil, false
		}
		assigned[index], used[value], next[index] = true, true, value
	}
	return next, len(used) == len(initial)
}

// Keep the indexes of existing values that still have a source row. Reuse
// idle slots before extending the dictionary so repeated refreshes stay bounded.
func remapCalcSumValues(initial, rows []float64) ([]float64, []int) {
	present := make(map[float64]bool, len(rows))
	for _, value := range rows {
		present[value] = true
	}
	indexByValue := make(map[float64]int, len(initial))
	var idle []int
	for index, value := range initial {
		if present[value] {
			indexByValue[value] = index
		} else {
			idle = append(idle, index)
		}
	}
	values := slices.Clone(initial)
	indexes := make([]int, len(rows))
	for i, value := range rows {
		index, found := indexByValue[value]
		if !found {
			if len(idle) > 0 {
				index, idle = idle[0], idle[1:]
				values[index] = value
			} else {
				index = len(values)
				values = append(values, value)
			}
			indexByValue[value] = index
		}
		indexes[i] = index
	}
	return values, indexes
}
