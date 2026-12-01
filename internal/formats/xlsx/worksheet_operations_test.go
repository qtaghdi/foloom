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

func TestWorksheetOperationsPersistWithUndoAndRedo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sheets.xlsx")
	file := excelize.NewFile()
	if err := file.SetCellValue("Sheet1", "A1", 12); err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellFormula("Sheet1", "B1", "A1*2"); err != nil {
		t.Fatal(err)
	}
	if err := file.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()

	session, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if session != nil {
			_ = session.Close()
		}
	}()
	step := func(revision uint64, op Operation, sheets ...string) {
		t.Helper()
		snapshot, err := session.Apply(revision, "human", []Operation{op})
		if err != nil || snapshot.Revision != revision+1 || !slices.Equal(snapshot.Sheets, sheets) || !snapshot.CanUndo {
			t.Fatalf("%s snapshot %+v, %v", op.Type, snapshot, err)
		}
		if len(snapshot.Sheets) != len(snapshot.SheetDimensions) {
			t.Fatalf("sheet dimensions are stale %+v", snapshot.SheetDimensions)
		}
	}
	step(1, Operation{Type: "add_sheet", Sheet: "계획"}, "Sheet1", "계획")
	step(2, Operation{Type: "rename_sheet", Sheet: "계획", NewName: "분기 예산"}, "Sheet1", "분기 예산")
	step(3, Operation{Type: "set_cell", Sheet: "분기 예산", Cell: "A1", Value: "보존할 값"}, "Sheet1", "분기 예산")
	step(4, Operation{Type: "delete_sheet", Sheet: "분기 예산"}, "Sheet1")
	restored, err := session.RestoreHistory(5, "human", "undo")
	if err != nil || restored.Revision != 6 || !restored.CanRedo || !slices.Equal(restored.Sheets, []string{"Sheet1", "분기 예산"}) {
		t.Fatalf("undo %+v, %v", restored, err)
	}
	result, err := session.ReadRange("분기 예산", "A1")
	if err != nil || result.Rows[0][0].Value != "보존할 값" {
		t.Fatalf("undo did not restore the sheet contents %+v, %v", result, err)
	}
	redone, err := session.RestoreHistory(6, "human", "redo")
	if err != nil || redone.Revision != 7 || !slices.Equal(redone.Sheets, []string{"Sheet1"}) {
		t.Fatalf("redo %+v, %v", redone, err)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	session, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := session.Snapshot(); got.Revision != 7 || !slices.Equal(got.Sheets, []string{"Sheet1"}) {
		t.Fatalf("unexpected reopen %+v", got)
	}
	result, err = session.ReadRange("Sheet1", "A1:B1")
	if err != nil || result.Rows[0][0].Value != "12" || result.Rows[0][1].Formula != "A1*2" {
		t.Fatalf("unrelated worksheet changed %+v, %v", result, err)
	}
}

func TestUnsafeWorksheetChangesLeaveBytesAndRevisionUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dependent.xlsx")
	file := excelize.NewFile()
	if _, err := file.NewSheet("Bob's Budget"); err != nil {
		t.Fatal(err)
	}
	if err := file.SetSheetVisible("Bob's Budget", false); err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellFormula("Sheet1", "A1", "'Bob''s Budget'!B2*2"); err != nil {
		t.Fatal(err)
	}
	if err := file.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	session, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		op   Operation
		want string
	}{
		{Operation{Type: "add_sheet", Sheet: "sheet1"}, "already exists"},
		{Operation{Type: "add_sheet", Sheet: "invalid/name"}, "invalid worksheet name"},
		{Operation{Type: "rename_sheet", Sheet: "Sheet1", NewName: "History"}, "invalid worksheet name"},
		{Operation{Type: "rename_sheet", Sheet: "Sheet1", NewName: strings.Repeat("😀", 16)}, "invalid worksheet name"},
		{Operation{Type: "rename_sheet", Sheet: "Bob's Budget", NewName: "Plan"}, "may reference"},
		{Operation{Type: "delete_sheet", Sheet: "Bob's Budget"}, "may reference"},
		{Operation{Type: "delete_sheet", Sheet: "Sheet1"}, "last visible worksheet"},
	} {
		if _, err := session.Apply(1, "ai", []Operation{test.op}); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("%+v returned %v, expected %q", test.op, err, test.want)
		}
	}
	mixed := []Operation{{Type: "add_sheet", Sheet: "Plan"}, {Type: "set_cell", Sheet: "Sheet1", Cell: "B1", Value: 5}}
	if _, err := session.Apply(1, "ai", mixed); err == nil || !strings.Contains(err.Error(), "own operation request") {
		t.Fatalf("mixed batch was not rejected %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("rejected operations changed file", err)
	}
	if snapshot := session.Snapshot(); snapshot.Revision != 1 || snapshot.CanUndo || snapshot.Sequence != 0 {
		t.Fatalf("rejected operations changed revision, events or history %+v", snapshot)
	}
}

func TestWorksheetChangesRespectWorkbookProtectionAndStructuredTables(t *testing.T) {
	for _, test := range []struct {
		name  string
		setup func(*excelize.File) error
		op    Operation
		want  string
	}{
		{
			name: "protected workbook",
			setup: func(file *excelize.File) error {
				return file.ProtectWorkbook(&excelize.WorkbookProtectionOptions{LockStructure: true})
			},
			op:   Operation{Type: "add_sheet", Sheet: "New"},
			want: "workbook structure is protected",
		},
		{
			name: "structured table",
			setup: func(file *excelize.File) error {
				return file.AddTable("Sheet2", &excelize.Table{Range: "A1:B3", Name: "InputTable"})
			},
			op:   Operation{Type: "delete_sheet", Sheet: "Sheet2"},
			want: "structured tables cannot be deleted",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "structure.xlsx")
			file := excelize.NewFile()
			if _, err := file.NewSheet("Sheet2"); err != nil {
				t.Fatal(err)
			}
			if err := test.setup(file); err != nil {
				t.Fatal(err)
			}
			if err := file.SaveAs(path); err != nil {
				t.Fatal(err)
			}
			_ = file.Close()
			session, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			if _, err := session.Apply(1, "human", []Operation{test.op}); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("unexpected worksheet operation response %v", err)
			}
			if snapshot := session.Snapshot(); snapshot.Revision != 1 || !slices.Equal(snapshot.Sheets, []string{"Sheet1", "Sheet2"}) {
				t.Fatalf("workbook changed %+v", snapshot)
			}
		})
	}
}
