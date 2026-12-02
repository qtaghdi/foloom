package xlsx

import (
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestStructuredReferenceCacheInvalidatedByTableResize(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "Structured reference.xlsx")
	book := excelize.NewFile()
	defer book.Close()
	if _, err := book.NewSheet("Results"); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		book.SetCellStr("Sheet1", "A1", "Units"),
		book.SetCellInt("Sheet1", "A2", 39),
		book.SetCellInt("Sheet1", "A3", 30),
		book.AddTable("Sheet1", &excelize.Table{Range: "A1:A2", Name: "Sales"}),
		book.SetCellInt("Results", "A1", 39),
		book.SetCellFormula("Results", "A1", "SUM(Sales[Units])"),
		book.SaveAs(filename),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	session, err := Open(filename)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	resize := Operation{Type: "resize_table", Sheet: "Sheet1", TableName: "Sales", Range: "A1:A2"}
	if result, err := session.Apply(1, "human", []Operation{resize}); err != nil || result.Revision != 1 {
		t.Fatal("unchanged table range should keep the revision and cache", err)
	}
	before, err := session.ReadRange("Results", "A1")
	if err != nil || before.Rows[0][0].FormulaValueStatus != "cached" || before.Rows[0][0].Value != "39" {
		t.Fatalf("expected the original saved formula cache: %+v %v", before, err)
	}
	resize.Range = "A1:A3"
	if _, err := session.Apply(1, "human", []Operation{resize}); err != nil {
		t.Fatal(err)
	}
	after, err := session.ReadRange("Results", "A1")
	if err != nil || after.Rows[0][0].FormulaValueStatus != "unavailable" || after.Rows[0][0].Formula != "SUM(Sales[Units])" || after.Rows[0][0].Value != "" {
		t.Fatalf("resize did not invalidate the outdated formula cache: %+v %v", after, err)
	}
}

func TestFormulaCachesFollowSavedRevisionAcrossWorksheets(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "derived.xlsx")
	book := excelize.NewFile()
	defer book.Close()
	if _, err := book.NewSheet("Results"); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		book.SetCellInt("Sheet1", "A1", 21),
		book.SetCellInt("Sheet1", "B1", 42),
		book.SetCellFormula("Sheet1", "B1", "A1*2"),
		book.SetCellInt("Results", "A1", 43),
		book.SetCellFormula("Results", "A1", "INDIRECT(\"Sheet1!B1\")+1"),
		book.SetCellInt("Results", "B1", 77),
		book.SaveAs(filename),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}

	open := func() *Session {
		t.Helper()
		session, err := Open(filename)
		if err != nil {
			t.Fatal(err)
		}
		return session
	}
	assertComputedValue := func(session *Session, sheet, cell, expression, wantValue, wantStatus string) {
		t.Helper()
		data, err := session.ReadRange(sheet, cell)
		if err != nil {
			t.Fatal(err)
		}
		got := data.Rows[0][0]
		if got.Formula != expression || got.Value != wantValue || got.FormulaValueStatus != wantStatus {
			t.Fatalf("%s!%s: got %+v, want %q with value %q and status %q", sheet, cell, got, expression, wantValue, wantStatus)
		}
	}
	assertCaches := func(session *Session, direct, indirect, status string) {
		t.Helper()
		assertComputedValue(session, "Sheet1", "B1", "A1*2", direct, status)
		assertComputedValue(session, "Results", "A1", "INDIRECT(\"Sheet1!B1\")+1", indirect, status)
		assertComputedValue(session, "Results", "B1", "", "77", "")
	}

	session := open()
	assertCaches(session, "42", "43", "cached")
	next, err := session.Apply(1, "human", []Operation{{Type: "set_cell", Sheet: "Sheet1", Cell: "A1", Value: 22}})
	if err != nil {
		t.Fatal(err)
	}
	assertCaches(session, "", "", "unavailable")
	_ = session.Close()

	reopened := open()
	defer reopened.Close()
	assertCaches(reopened, "", "", "unavailable")
	undo, err := reopened.RestoreHistory(next.Revision, "human", "undo")
	if err != nil {
		t.Fatal(err)
	}
	assertCaches(reopened, "42", "43", "cached")
	if _, err := reopened.RestoreHistory(undo.Revision, "human", "redo"); err != nil {
		t.Fatal(err)
	}
	assertCaches(reopened, "", "", "unavailable")
}
