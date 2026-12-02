package officeqa

import (
	"bytes"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/xlsx"
	"github.com/xuri/excelize/v2"
)

func buildWideCalcPivot(t *testing.T, filename string) {
	t.Helper()
	file := excelize.NewFile()
	for _, sheet := range []string{"Summary", "Counts", "Independent"} {
		if _, err := file.NewSheet(sheet); err != nil {
			t.Fatal(err)
		}
	}
	rows := [][]any{
		{"Info", "Amount", "Market", "SKU", "Team", "Status", nil, "Group", "Region", "Units"},
		{"first", 12, "East", 104, "A", "ready", nil, "X", "North", 5},
		{"second", 12, "West", 123, "B", nil, nil, "Y", "South", 9},
		{"third", 27, "East", 104, "C", nil},
		nil, nil,
		{"Info", "Amount", "Market", "SKU", "Team", "Status"},
		{"first", 12, "East", 104, "A", "ready"},
		{"second", 12, "West", 123, "B", nil},
	}
	for i, row := range rows {
		if row == nil {
			continue
		}
		if err := file.SetSheetRow("Sheet1", "B"+strconv.Itoa(i+2), &row); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.SaveAs(filename); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	author := openWorkbook(t, filename)
	for _, job := range []struct {
		target, bounds, aggregate string
		row, col, value           int
	}{
		{"Summary", "B2:G5", "sum", 5, 3, 2},
		{"Counts", "B8:G10", "count", 5, 3, 6},
		{"Independent", "I2:K4", "sum", 1, 2, 3},
	} {
		applyWorkbook(t, author, xlsx.Operation{Type: "create_pivot", Sheet: "Sheet1", Range: job.bounds,
			Pivot: &xlsx.PivotSpec{OutputSheet: job.target, Rows: job.row, Columns: job.col, Values: job.value, Aggregate: job.aggregate}})
	}
}

func TestCalcRefreshesWidePivotsWithIndependentFieldRoles(t *testing.T) {
	executable := requireLibreOffice(t)
	source := filepath.Join(t.TempDir(), "Wide Pivot source.xlsx")
	buildWideCalcPivot(t, source)
	const filter = "xlsx:Calc MS Excel 2007 XML"
	native := resaveWithLibreOffice(t, executable, source, filter)
	book := openWorkbook(t, native)
	checkCell(t, book, "Summary", "D6", "51")
	checkCell(t, book, "Counts", "D5", "1")
	checkCell(t, book, "Independent", "D5", "14")
	set := func(address string, value any) {
		t.Helper()
		applyWorkbook(t, book, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: address, Value: value})
	}
	sum := xlsx.Operation{Type: "refresh_pivot", Sheet: "Summary"}
	count := xlsx.Operation{Type: "refresh_pivot", Sheet: "Counts"}
	mustReject := func(op xlsx.Operation) {
		t.Helper()
		rev, before := book.Snapshot().Revision, documentBytes(t, native)
		if _, err := book.Apply(rev, "office-qa", []xlsx.Operation{op}); err == nil ||
			!strings.Contains(err.Error(), "cache indexes or source labels are different") ||
			book.Snapshot().Revision != rev || !bytes.Equal(before, documentBytes(t, native)) {
			t.Fatalf("changed a source column outside the value field: %v", err)
		}
		if _, err := book.RestoreHistory(rev, "office-qa", "undo"); err != nil {
			t.Fatal(err)
		}
	}
	set("E3", "104")
	mustReject(sum)
	set("F4", "Moved team")
	mustReject(sum)
	set("C3", 14.5)

	fieldPattern := regexp.MustCompile(`<cacheField\b[^>]*>.*?</cacheField>`)
	recordPattern := regexp.MustCompile(`<r>.*?</r>`)
	indexPattern := regexp.MustCompile(`<x v="[0-9]+"/>`)
	checkRefresh := func(op xlsx.Operation, sourceRange, sheetPart string, valueField int) {
		t.Helper()
		revision, before := book.Snapshot().Revision, documentBytes(t, native)
		afterSnapshot, err := book.Apply(revision, "office-qa", []xlsx.Operation{op})
		if err != nil || afterSnapshot.Revision != revision+1 {
			t.Fatalf("could not refresh %s: %+v %v", op.Sheet, afterSnapshot, err)
		}
		after := documentBytes(t, native)
		previousParts, parts := xlsxZIPParts(t, before), xlsxZIPParts(t, after)
		if len(parts) != len(previousParts) {
			t.Fatal("refresh changed package inventory")
		}
		var cachePart string
		for name, data := range previousParts {
			if strings.Contains(name, "/pivotCacheDefinition") && bytes.Contains(data, []byte(`ref="`+sourceRange+`"`)) {
				cachePart = name
			}
		}
		if cachePart == "" {
			t.Fatal("missing native cache for " + sourceRange)
		}
		recordPart := strings.Replace(cachePart, "Definition", "Records", 1)
		for part, previous := range previousParts {
			if same := bytes.Equal(previous, parts[part]); same == slices.Contains([]string{cachePart, recordPart, sheetPart}, part) {
				t.Fatalf("unexpected part difference for %s: %s", op.Sheet, part)
			}
		}
		assertOnlyValue := func(before, after [][]byte) {
			t.Helper()
			if len(before) != 6 || len(after) != 6 {
				t.Fatal("missing one of the six source fields")
			}
			for i := range before {
				if i != valueField && !bytes.Equal(before[i], after[i]) {
					t.Fatalf("unselected source field %d changed", i)
				}
			}
		}
		beforeFields, afterFields := fieldPattern.FindAll(previousParts[cachePart], -1), fieldPattern.FindAll(parts[cachePart], -1)
		assertOnlyValue(beforeFields, afterFields)
		if bytes.Equal(beforeFields[valueField], afterFields[valueField]) {
			t.Fatal("value dictionary not patched")
		}
		beforeRecords, afterRecords := recordPattern.FindAll(previousParts[recordPart], -1), recordPattern.FindAll(parts[recordPart], -1)
		var changedRows int
		if len(beforeRecords) != len(afterRecords) {
			t.Fatal("cache record count changed")
		}
		for i := range beforeRecords {
			a, b := indexPattern.FindAll(beforeRecords[i], -1), indexPattern.FindAll(afterRecords[i], -1)
			assertOnlyValue(a, b)
			if !bytes.Equal(a[valueField], b[valueField]) {
				changedRows++
			}
		}
		if changedRows != 1 {
			t.Fatalf("changed %d indexed rows, want one", changedRows)
		}
		if snapshot, err := book.Apply(afterSnapshot.Revision, "office-qa", []xlsx.Operation{op}); err != nil ||
			snapshot.Revision != afterSnapshot.Revision || !bytes.Equal(after, documentBytes(t, native)) {
			t.Fatalf("unchanged refresh wrote a revision: %+v %v", snapshot, err)
		}
		if _, err := book.RestoreHistory(revision+1, "office-qa", "undo"); err != nil || !bytes.Equal(before, documentBytes(t, native)) {
			t.Fatalf("undo did not restore the exact pre-refresh file: %v", err)
		}
		if _, err := book.RestoreHistory(revision+2, "office-qa", "redo"); err != nil || !bytes.Equal(after, documentBytes(t, native)) {
			t.Fatalf("redo did not restore the exact refreshed file: %v", err)
		}
	}
	checkRefresh(sum, "B2:G5", "xl/worksheets/sheet2.xml", 1)
	checkCell(t, book, "Summary", "D6", "53.5")
	checkCell(t, book, "Summary", "C4", "12")
	set("G10", "queued")
	checkRefresh(count, "B8:G10", "xl/worksheets/sheet3.xml", 5)
	for _, result := range []struct{ sheet, cell, value string }{{"Counts", "D5", "2"}, {"Summary", "D6", "53.5"}, {"Independent", "D5", "14"}} {
		checkCell(t, book, result.sheet, result.cell, result.value)
	}
	// Check both independent results through the stable native exporter.
	reopened := openWorkbook(t, resaveWithLibreOffice(t, executable, native, filter))
	checkCell(t, reopened, "Counts", "D5", "2")
	checkCell(t, reopened, "Summary", "D6", "53.5")
	checkCell(t, reopened, "Independent", "D5", "14")
	applyWorkbook(t, reopened, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "C5", Value: 30})
	applyWorkbook(t, reopened, sum)
	checkCell(t, reopened, "Summary", "D6", "56.5")
	checkCell(t, reopened, "Counts", "D5", "2")
	checkCell(t, reopened, "Independent", "D5", "14")
}
