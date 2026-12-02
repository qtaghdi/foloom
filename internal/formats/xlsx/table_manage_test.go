package xlsx

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestNativeTableSortAndResizeRetainRowsAndPackage(t *testing.T) {
	book := excelize.NewFile()
	defer book.Close()
	if _, err := book.NewSheet("Separate"); err != nil {
		t.Fatal(err)
	}
	for row, values := range [][]any{{"Item", "Price"}, {"Third", 30}, {"First", 10}, {"Second", 20}, {"Fourth", 40}} {
		cell, _ := excelize.CoordinatesToCellName(1, row+1)
		if err := book.SetSheetRow("Sheet1", cell, &values); err != nil {
			t.Fatal(err)
		}
	}
	if err := book.SetCellStr("Separate", "A1", "unrelated sheet"); err != nil {
		t.Fatal(err)
	}
	if err := book.SetCellStr("Sheet1", "E2", "same row outside table"); err != nil {
		t.Fatal(err)
	}
	style, err := book.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		t.Fatal(err)
	}
	if err := book.SetCellStyle("Sheet1", "A3", "A3", style); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "Native sort.xlsx")
	if err := book.SaveAs(file); err != nil {
		t.Fatal(err)
	}
	session, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	apply := func(op Operation) Snapshot {
		t.Helper()
		op.Sheet = "Sheet1"
		if op.Type != "set_formula" {
			op.TableName = "Inventory"
		}
		next, err := session.Apply(session.Snapshot().Revision, "human", []Operation{op})
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	apply(Operation{Type: "create_table", Range: "A1:B4"})
	beforeResize, _ := os.ReadFile(file)
	apply(Operation{Type: "resize_table", Range: "A1:B5"})
	beforeSort, _ := os.ReadFile(file)
	assertOtherPartsEqual(t, beforeResize, beforeSort, "xl/tables/table1.xml")
	sorted := apply(Operation{Type: "sort_table", TableSort: &TableSort{Column: 2}})
	final, _ := os.ReadFile(file)
	assertOtherPartsEqual(t, beforeSort, final, "xl/tables/table1.xml", "xl/worksheets/sheet1.xml")
	parts, _, _, err := conditionalPackageParts(final, "Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := readWorksheetForValidation(parts["xl/tables/table1.xml"])
	if err != nil || !strings.Contains(string(raw), `<sortCondition ref="B2:B5" descending="false"/>`) {
		t.Fatalf("expected native sort state: %s, %v", raw, err)
	}
	read, err := session.ReadRange("Sheet1", "A1:E5")
	if err != nil || read.Rows[1][0].Value != "First" || read.Rows[2][0].Value != "Second" ||
		read.Rows[3][0].Value != "Third" || read.Rows[4][0].Value != "Fourth" ||
		read.Rows[1][4].Value != "same row outside table" || read.Tables[0].Range != "A1:B5" {
		t.Fatalf("unexpected sorted worksheet: %+v %v", read, err)
	}
	styled, err := session.file.GetCellStyle("Sheet1", "A2")
	if err != nil || styled != style {
		t.Fatal("source cell style did not move with the record", styled, err)
	}
	for _, operation := range []Operation{
		{Type: "resize_table", Sheet: "Sheet1", TableName: "Inventory", Range: "A1:C5"},
		{Type: "sort_table", Sheet: "Sheet1", TableName: "Inventory", TableSort: &TableSort{Column: 3}},
	} {
		if _, err := session.Apply(sorted.Revision, "ai", []Operation{operation}); err == nil {
			t.Fatal("invalid table operation was accepted", operation)
		}
	}
	disk, _ := os.ReadFile(file)
	if !bytes.Equal(disk, final) || session.Snapshot().Revision != sorted.Revision {
		t.Fatal("rejected edit mutated the file or revision")
	}
	restored, err := session.RestoreHistory(sorted.Revision, "human", "undo")
	if err != nil {
		t.Fatal(err)
	}
	disk, _ = os.ReadFile(file)
	if !bytes.Equal(disk, beforeSort) {
		t.Fatal("undo changed the preceding bytes")
	}
	if _, err := session.RestoreHistory(restored.Revision, "human", "redo"); err != nil {
		t.Fatal(err)
	}
	apply(Operation{Type: "resize_table", Range: "A1:B4"})
	apply(Operation{Type: "set_formula", Cell: "F1", Formula: "A2"})
	beforeRejection, _ := os.ReadFile(file)
	revision := session.Snapshot().Revision
	if _, err := session.Apply(revision, "ai", []Operation{{Type: "sort_table", Sheet: "Sheet1",
		TableName: "Inventory", TableSort: &TableSort{Column: 2, Descending: true}}}); err == nil {
		t.Fatal("sort accepted unknown formula dependencies")
	}
	disk, _ = os.ReadFile(file)
	if !bytes.Equal(disk, beforeRejection) || session.Snapshot().Revision != revision {
		t.Fatal("formula restriction changed package or revision")
	}
}

func TestNativeTableResizeRejectsMergedAndArrayRegions(t *testing.T) {
	const start = `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`
	for _, sheet := range []string{
		start + `<sheetData/><mergeCells><mergeCell ref="A5:A6"/></mergeCells></worksheet>`,
		start + `<sheetData><row r="1"><c r="A1"><f t="array" ref="A4:B6">ROW()</f></c></row></sheetData></worksheet>`,
	} {
		bounds, _ := validationRef("A1:B5")
		if _, err := inspectTableRows([]byte(sheet), bounds, false); err == nil {
			t.Fatalf("accepted overlapping structure: %s", sheet)
		}
	}
}
