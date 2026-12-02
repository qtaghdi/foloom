package xlsx

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestNativePivotCreatesValuesAndProtectsOtherParts(t *testing.T) {
	for _, aggregate := range []string{"sum", "count"} {
		t.Run(aggregate, func(t *testing.T) {
			book := excelize.NewFile()
			defer book.Close()
			if _, err := book.NewSheet("Summary"); err != nil {
				t.Fatal(err)
			}
			for row, values := range [][]any{
				{"Team", "Region", "Units", "Quarter"},
				{"A", "North", 12, "Q1"}, {"A", "South", 15, "Q2"},
				{"B", "North", 5, "Q1"}, {"B", "South", 17, "Q2"},
			} {
				address, _ := excelize.CoordinatesToCellName(1, row+1)
				if err := book.SetSheetRow("Sheet1", address, &values); err != nil {
					t.Fatal(err)
				}
			}
			file := filepath.Join(t.TempDir(), "Pivot exercise.xlsx")
			if err := book.SaveAs(file); err != nil {
				t.Fatal(err)
			}
			initial, _ := os.ReadFile(file)
			session, err := Open(file)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			pivot := &PivotSpec{OutputSheet: "Summary", Rows: 1, Columns: 2, Values: 3, Filter: 4, Aggregate: aggregate}
			operation := Operation{Type: "create_pivot", Sheet: "Sheet1", Range: "A1:D5", Pivot: pivot}
			snapshot, err := session.Apply(session.Snapshot().Revision, "human", []Operation{operation})
			if err != nil {
				t.Fatal(err)
			}
			native, _ := os.ReadFile(file)
			assertOtherPartsEqual(t, initial, native, "[Content_Types].xml", pivotWorkbookPath, pivotWorkbookRels,
				"xl/worksheets/sheet2.xml", "xl/worksheets/_rels/sheet2.xml.rels", pivotDefinitionPath, pivotDefinitionRels, pivotTablePath)
			parts, _, _, err := conditionalPackageParts(native, "Summary")
			if err != nil {
				t.Fatal(err)
			}
			definition, err := readWorksheetForValidation(parts[pivotTablePath])
			if err != nil || !strings.Contains(string(definition), `subtotal="`+aggregate+`"`) ||
				!strings.Contains(string(definition), "<pageFields") {
				t.Fatal("missing native aggregation/filter", string(definition), err)
			}
			grid, err := session.ReadRange("Summary", "A1:D7")
			expected := "49"
			if aggregate == "count" {
				expected = "4"
			}
			if err != nil || grid.Rows[0][0].Value != "Quarter" || grid.Rows[3][1].Value != "North" ||
				grid.Rows[6][3].Value != expected {
				t.Fatal("report was not populated", grid, err)
			}
			if _, err := session.Apply(snapshot.Revision, "ai", []Operation{operation}); err == nil {
				t.Fatal("existing pivot should be protected")
			}
			disk, _ := os.ReadFile(file)
			if !bytes.Equal(disk, native) || session.Snapshot().Revision != snapshot.Revision {
				t.Fatal("rejected request changed workbook")
			}
			if _, err := session.RestoreHistory(snapshot.Revision, "human", "undo"); err != nil {
				t.Fatal(err)
			}
			disk, _ = os.ReadFile(file)
			if !bytes.Equal(disk, initial) {
				t.Fatal("undo did not restore original")
			}
		})
	}
}

func TestNativePivotPreservesEmptyRowsWithCustomProperties(t *testing.T) {
	const source = `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="3" hidden="1" ht="40" customHeight="1"/></sheetData></worksheet>`
	if result, err := renderPivotReportBlankSheet([]byte(source), [][]any{{"Label", float64(7)}}); err == nil || result != nil {
		t.Fatal("custom row metadata must be preserved by refusing this destination")
	}
}

func TestNativePivotClearsFormulasDependingOnTheReport(t *testing.T) {
	book := excelize.NewFile()
	defer book.Close()
	if _, err := book.NewSheet("Summary"); err != nil {
		t.Fatal(err)
	}
	if _, err := book.NewSheet("Witness"); err != nil {
		t.Fatal(err)
	}
	head, data := []any{"Team", "Region", "Units"}, []any{"A", "East", 12}
	file := filepath.Join(t.TempDir(), "Cached report.xlsx")
	for _, err := range []error{book.SetSheetRow("Sheet1", "A1", &head), book.SetSheetRow("Sheet1", "A2", &data),
		book.SetCellInt("Witness", "A1", 0), book.SetCellFormula("Witness", "A1", "SUM(Summary!B3)"), book.SaveAs(file)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	session, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if _, err := session.Apply(1, "human", []Operation{{Type: "create_pivot", Sheet: "Sheet1", Range: "A1:C2",
		Pivot: &PivotSpec{OutputSheet: "Summary", Rows: 1, Columns: 2, Values: 3, Aggregate: "sum"}}}); err != nil {
		t.Fatal(err)
	}
	witness, err := session.ReadRange("Witness", "A1")
	if err != nil {
		t.Fatal(err)
	}
	cell := witness.Rows[0][0]
	if cell.FormulaValueStatus != "unavailable" || cell.Value != "" || cell.Formula != "SUM(Summary!B3)" {
		t.Fatal("old report cache was not discarded", cell)
	}
	disk, _ := os.ReadFile(file)
	parts, _, _, err := conditionalPackageParts(disk, "Summary")
	if err != nil {
		t.Fatal(err)
	}
	workbook, err := readWorksheetForValidation(parts[pivotWorkbookPath])
	if err != nil || !strings.Contains(string(workbook), `fullCalcOnLoad="1"`) || !strings.Contains(string(workbook), "pivotCaches") {
		t.Fatal("recalculation flags or pivot cache relation not saved", err)
	}
}
