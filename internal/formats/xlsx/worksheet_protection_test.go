package xlsx

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestProtectedWorksheetRejectsLockedEditsBeforePersistence(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "protected.xlsx")
	book := excelize.NewFile()
	t.Cleanup(func() { _ = book.Close() })
	unlocked, err := book.NewStyle(&excelize.Style{Protection: &excelize.Protection{Locked: false}})
	if err != nil {
		t.Fatal(err)
	}
	for _, setup := range []error{
		book.SetCellInt("Sheet1", "A1", 99),
		book.SetCellInt("Sheet1", "B1", 10),
		book.SetCellStyle("Sheet1", "B1", "B2", unlocked),
		book.SetColStyle("Sheet1", "D", unlocked),
		book.MergeCell("Sheet1", "B2", "C2"),
		book.ProtectSheet("Sheet1", &excelize.SheetProtectionOptions{Password: "fixture"}),
		book.SaveAs(filename),
	} {
		if setup != nil {
			t.Fatal(setup)
		}
	}

	session, err := Open(filename)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	initial := session.Snapshot()
	if !slices.ContainsFunc(initial.Warnings, func(warning FeatureWarning) bool { return warning.Feature == "worksheet protection" }) {
		t.Fatalf("missing protection warning: %+v", initial.Warnings)
	}
	original, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	allowed := Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "B1", Value: 50}
	for _, op := range []Operation{
		{Type: "set_cell", Sheet: "Sheet1", Cell: "A1", Value: 20},
		{Type: "set_formula", Sheet: "Sheet1", Cell: "B2", Formula: "A1*2"},
		{Type: "set_cell", Sheet: "Sheet1", Cell: "D20", Value: 20},
		{Type: "paste_range", Sheet: "Sheet1", Range: "A1:B1", Cells: [][]CellInput{{{Value: 1}, {Value: 2}}}},
		{Type: "insert_rows", Sheet: "Sheet1", Index: 1, Count: 1},
		{Type: "set_format", Sheet: "Sheet1", Range: "B1", Format: &CellFormat{}},
	} {
		if _, err := session.Apply(initial.Revision, "human", []Operation{allowed, op}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "protect") {
			t.Fatalf("protected operation accepted or misclassified: %+v, %v", op, err)
		}
	}
	if _, err := session.Apply(initial.Revision, "ai", []Operation{{Type: "rename_sheet", Sheet: "Sheet1", NewName: "Renamed"}}); err == nil || !strings.Contains(err.Error(), "protected worksheet") {
		t.Fatalf("protected rename: %v", err)
	}
	current, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	if after := session.Snapshot(); !bytes.Equal(original, current) || after.Revision != initial.Revision ||
		after.CanUndo || after.CanRedo || after.Sequence != initial.Sequence {
		t.Fatalf("rejected changes modified the workbook or history: initial %+v, got %+v", initial, after)
	}

	edited, err := session.Apply(initial.Revision, "ai", []Operation{allowed})
	if err != nil || edited.Revision != initial.Revision+1 {
		t.Fatalf("unlocked cell rejected: %+v, %v", edited, err)
	}
	saved, err := excelize.OpenFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	defer saved.Close()
	if value, err := saved.GetCellValue("Sheet1", "B1"); err != nil || value != "50" {
		t.Fatalf("unexpected saved value: %q, %v", value, err)
	}
	savedBytes, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	protections, err := captureWorksheetProtections(savedBytes)
	if err != nil || !protections["Sheet1"].cellsProtected || !protections["Sheet1"].allowsCell("B1") {
		t.Fatalf("saved sheet lost cell protection settings: %+v, %v", protections, err)
	}
	undo, err := session.RestoreHistory(edited.Revision, "human", "undo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Apply(undo.Revision, "human", []Operation{{Type: "set_cell", Sheet: "Sheet1", Cell: "A1", Value: "still locked"}}); err == nil {
		t.Fatal("undo removed protection")
	}
	reopened, err := Open(filename)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if _, err := reopened.Apply(undo.Revision, "human", []Operation{{Type: "set_cell", Sheet: "Sheet1", Cell: "A1", Value: "still locked"}}); err == nil {
		t.Fatal("reopen removed protection")
	}
}
