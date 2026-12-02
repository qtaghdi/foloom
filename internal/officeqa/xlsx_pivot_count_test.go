package officeqa

import (
	"bytes"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/xlsx"
	"github.com/xuri/excelize/v2"
)

func TestCalcResavesPivotCountWithTextAndBlanks(t *testing.T) {
	executable := requireLibreOffice(t)
	path := filepath.Join(t.TempDir(), "Count tickets.xlsx")
	author := excelize.NewFile()
	for _, sheet := range []string{"Count", "Sum"} {
		if _, err := author.NewSheet(sheet); err != nil {
			t.Fatal(err)
		}
	}
	data := [][]any{
		{"Team", "Region", "Ticket", "Units"},
		{"A", "East", "ticket", 2},
		{"A", "West", nil, 3},
		{"B", "East", 0, 4},
		{"B", "West", false, 5},
		{"C", "East", nil, 6},
		{"C", "West", "", 7},
	}
	for i, row := range data {
		if err := author.SetSheetRow("Sheet1", "A"+strconv.Itoa(i+1), &row); err != nil {
			t.Fatal(err)
		}
	}
	if err := author.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	if err := author.Close(); err != nil {
		t.Fatal(err)
	}
	s := openWorkbook(t, path)
	create := func(name, aggregate string, field int) xlsx.Operation {
		return xlsx.Operation{Type: "create_pivot", Sheet: "Sheet1", Range: "A1:D7",
			Pivot: &xlsx.PivotSpec{OutputSheet: name, Rows: 1, Columns: 2, Values: field, Aggregate: aggregate}}
	}
	applyWorkbook(t, s, create("Count", "count", 3))
	applyWorkbook(t, s, create("Sum", "sum", 4))
	verify := func(s *xlsx.Session, total, westA, westTotal string) {
		t.Helper()
		for _, expected := range []struct{ cell, value string }{
			{"B3", "1"}, {"C3", westA}, {"B4", "1"}, {"C4", "1"},
			{"A5", "C"}, {"B5", ""}, {"C5", ""}, {"D5", ""},
			{"B6", "2"}, {"C6", westTotal}, {"D6", total},
		} {
			checkCell(t, s, "Count", expected.cell, expected.value)
		}
		checkCell(t, s, "Sum", "D6", "27")
	}
	verify(s, "3", "", "1")
	configure := func(aggregate string, field int) {
		applyWorkbook(t, s, xlsx.Operation{Type: "configure_pivot", Sheet: "Count",
			Pivot: &xlsx.PivotSpec{Rows: 1, Columns: 2, Values: field, Aggregate: aggregate}})
	}
	configure("sum", 4)
	checkCell(t, s, "Count", "D6", "27")
	configure("count", 3)
	verify(s, "3", "", "1")

	refresh := xlsx.Operation{Type: "refresh_pivot", Sheet: "Count"}
	applyWorkbook(t, s, xlsx.Operation{Type: "set_formula", Sheet: "Sheet1", Cell: "C3", Formula: "1+1"})
	before, rev := documentBytes(t, path), s.Snapshot().Revision
	if _, err := s.Apply(rev, "office-qa", []xlsx.Operation{refresh}); err == nil {
		t.Fatal("count refresh accepted a formula")
	}
	if s.Snapshot().Revision != rev || !bytes.Equal(before, documentBytes(t, path)) {
		t.Fatal("refused count refresh changed the document")
	}
	if _, err := s.RestoreHistory(rev, "office-qa", "undo"); err != nil {
		t.Fatal(err)
	}
	applyWorkbook(t, s, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "C3", Value: "followup"})
	parts := xlsxZIPParts(t, documentBytes(t, path))
	applyWorkbook(t, s, refresh)
	verify(s, "4", "1", "2")
	after := xlsxZIPParts(t, documentBytes(t, path))
	if len(parts) != len(after) {
		t.Fatal("refresh changed the workbook part inventory")
	}
	for name, original := range parts {
		if name != "xl/worksheets/sheet2.xml" && name != "xl/pivotTables/pivotTable1.xml" && !bytes.Equal(original, after[name]) {
			t.Fatalf("count refresh changed unrelated part %s", name)
		}
	}

	reopened := openWorkbook(t, resaveWithLibreOffice(t, executable, path, "xlsx:Calc MS Excel 2007 XML"))
	verify(reopened, "4", "1", "2")
}
