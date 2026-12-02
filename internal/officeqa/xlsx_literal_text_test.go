package officeqa

import (
	"path/filepath"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/xlsx"
	"github.com/xuri/excelize/v2"
)

func TestCalcResavesSpreadsheetMLLiteralCellText(t *testing.T) {
	const sheet = "Sheet1"
	executable := requireLibreOffice(t)
	filename := filepath.Join(t.TempDir(), "Literal cell text.xlsx")
	source := excelize.NewFile()
	style, err := source.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		source.SetCellStr(sheet, "D2", "인접 셀"),
		source.SetCellStyle(sheet, "D2", "D2", style),
		source.SetCellStr(sheet, "E2", "_x0042_"),
		source.SaveAs(filename),
		source.Close(),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	book := openWorkbook(t, filename)
	const adjacent = "_x0041__x00aF_"
	applyWorkbook(t, book, xlsx.Operation{Type: "set_cell", Sheet: sheet, Cell: "A2", Value: "_x0041_"})
	applyWorkbook(t, book, xlsx.Operation{Type: "paste_range", Sheet: sheet, Range: "B2:C2",
		Cells: [][]xlsx.CellInput{{{Value: adjacent}, {Value: "_x005F_"}}}})
	applyWorkbook(t, book, xlsx.Operation{Type: "set_cell", Sheet: sheet, Cell: "F2", Value: "_X0041_"})
	resave := resaveWithLibreOffice(t, executable, filename, "xlsx:Calc MS Excel 2007 XML")
	reopened := openWorkbook(t, resave)
	checkCell(t, reopened, sheet, "A2", "_x0041_")
	checkCell(t, reopened, sheet, "B2", adjacent)
	checkCell(t, reopened, sheet, "C2", "_x005F_")
	checkCell(t, reopened, sheet, "E2", "B")
	checkCell(t, reopened, sheet, "F2", "_X0041_")
	if cell := checkCell(t, reopened, sheet, "D2", "인접 셀"); cell.Style == nil || !cell.Style.Bold {
		t.Fatal("Calc resave lost bold on the neighboring cell")
	}
}
