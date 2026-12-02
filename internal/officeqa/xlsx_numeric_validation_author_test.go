package officeqa

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/xlsx"
	"github.com/xuri/excelize/v2"
)

func TestCalcResavesAuthoredNumericValidationReferences(t *testing.T) {
	const sheet = "Sheet1"
	executable := requireLibreOffice(t)
	source := filepath.Join(t.TempDir(), "Authored numeric bounds.xlsx")
	file := excelize.NewFile()
	list := excelize.NewDataValidation(true)
	list.SetSqref("C2:C4")
	style, err := file.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		file.SetCellInt(sheet, "B2", 6),
		file.SetCellInt(sheet, "H2", 5),
		file.SetCellInt(sheet, "I2", 12),
		file.SetCellStr(sheet, "J2", "11"),
		file.SetCellFormula(sheet, "K2", "3+2"),
		file.SetCellStr(sheet, "D3", "Outside the rule"),
		file.SetCellStyle(sheet, "D3", "D3", style),
		list.SetDropList([]string{"North", "South"}),
		file.AddDataValidation(sheet, list),
		file.SaveAs(source),
		file.Close(),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	book := openWorkbook(t, source)
	boundOp := func(rule xlsx.ValidationRule) xlsx.Operation {
		return xlsx.Operation{Type: "set_data_validation", Sheet: sheet, Range: "B2:B3", Validation: &rule}
	}
	reject := func(path string, session *xlsx.Session, operations ...xlsx.Operation) {
		t.Helper()
		original, revision := documentBytes(t, path), session.Snapshot().Revision
		if _, err := session.Apply(revision, "office-qa", operations); !errors.Is(err, xlsx.ErrDataValidation) ||
			session.Snapshot().Revision != revision || !bytes.Equal(original, documentBytes(t, path)) {
			t.Fatalf("protected numeric validation write wasn't rejected without changing the file or revision: %v", err)
		}
	}
	cells := func(cell string, value any) xlsx.Operation {
		return xlsx.Operation{Type: "set_cell", Sheet: sheet, Cell: cell, Value: value}
	}
	for _, address := range []string{"$B$2", "$J$2", "$K$2", "$L$2", "H2", "$H$2:$I$2", "'Sheet1'!$H$2", "[Other.xlsx]Sheet1!$H$2"} {
		reject(source, book, boundOp(xlsx.ValidationRule{Type: "whole", Operator: "lessThan", MinimumCell: address}))
	}
	five, tooHigh := 5.0, 13.0
	reject(source, book, boundOp(xlsx.ValidationRule{Type: "whole", Operator: "between", Minimum: &tooHigh, MaximumCell: "$I$2"}))
	reject(source, book, boundOp(xlsx.ValidationRule{Type: "whole", Operator: "lessThan", Minimum: &five, MinimumCell: "$I$2"}))
	reject(source, book, boundOp(xlsx.ValidationRule{Type: "whole", Operator: "lessThan", Minimum: &five, MaximumCell: "$I$2"}))

	first := boundOp(xlsx.ValidationRule{Type: "whole", Operator: "between", Minimum: &five, MaximumCell: "=$i$2"})
	original, start := documentBytes(t, source), book.Snapshot().Revision
	applyWorkbook(t, book, first)
	withRule := documentBytes(t, source)
	before, after := xlsxZIPParts(t, original), xlsxZIPParts(t, withRule)
	if len(before) != len(after) {
		t.Fatal("numeric rule creation changed the XLSX inventory")
	}
	const target = "xl/worksheets/sheet1.xml"
	for name, data := range before {
		if bytes.Equal(data, after[name]) == (name == target) {
			t.Fatalf("numeric rule creation changed unexpected part %s", name)
		}
	}
	checkCell(t, book, sheet, "B2", "6")
	assertRule := func(session *xlsx.Session, kind, lower, upper string, allowBlank bool) {
		t.Helper()
		result, err := session.ReadRange(sheet, "B2:B3")
		if err != nil || len(result.Validations) != 1 {
			t.Fatalf("reference rule not readable after save: %+v (%v)", result.Validations, err)
		}
		rule := result.Validations[0]
		if rule.Type != kind || rule.Operator != "between" || rule.Formula1 != lower || rule.Formula2 != upper ||
			rule.AllowBlank != allowBlank || !rule.ShowErrorMessage {
			t.Fatalf("incorrect referenced rule: %+v", rule)
		}
	}
	assertRule(book, "whole", "5", "$I$2", false)
	reject(source, book, cells("B2", 13))
	reject(source, book, cells("B2", "7"))
	reject(source, book, xlsx.Operation{Type: "paste_range", Sheet: sheet, Range: "B2:B3",
		Cells: [][]xlsx.CellInput{{{Value: 7}}, {{Value: "8"}}}})
	applyWorkbook(t, book, cells("B2", 12))
	reject(source, book, cells("B2", 13.5), cells("I2", 14))
	if _, err := book.Apply(book.Snapshot().Revision, "office-qa", []xlsx.Operation{cells("B2", 13), cells("I2", 14)}); err != nil {
		t.Fatal(err)
	}

	second := boundOp(xlsx.ValidationRule{Type: "decimal", Operator: "between", MinimumCell: "$H$2", MaximumCell: "$I$2", AllowBlank: true})
	applyWorkbook(t, book, second)
	assertRule(book, "decimal", "$H$2", "$I$2", true)
	reject(source, book, cells("B2", 14.5))
	reject(source, book, cells("B2", "13.75"))
	applyWorkbook(t, book, cells("B2", 13.75))
	applyWorkbook(t, book, cells("D4", "13.75"))
	const filter = "xlsx:Calc MS Excel 2007 XML"
	native := resaveWithLibreOffice(t, executable, source, filter)
	reopened := openWorkbook(t, native)
	assertRule(reopened, "decimal", "$H$2", "$I$2", true)
	checkCell(t, reopened, sheet, "B2", "13.75")
	checkCell(t, reopened, sheet, "D4", "13.75")
	nativeFile, err := excelize.OpenFile(native)
	if err != nil {
		t.Fatal(err)
	}
	numberKind, numericErr := nativeFile.GetCellType(sheet, "B2")
	textKind, textErr := nativeFile.GetCellType(sheet, "D4")
	closeErr := nativeFile.Close()
	if numericErr != nil || textErr != nil || closeErr != nil ||
		numberKind != excelize.CellTypeNumber || textKind != excelize.CellTypeSharedString {
		t.Fatalf("Calc must preserve the numeric and text cells distinctly: %v, %v, %v %v %v",
			numberKind, textKind, numericErr, textErr, closeErr)
	}
	if cell := checkCell(t, reopened, sheet, "D3", "Outside the rule"); cell.Style == nil || !cell.Style.Bold {
		t.Fatal("native resave lost unrelated cell style")
	}
	neighbors, err := reopened.ReadRange(sheet, "C2:C4")
	if err != nil || len(neighbors.Validations) != 1 || neighbors.Validations[0].Formula1 != `"North,South"` {
		t.Fatalf("native resave changed the neighboring list: %+v %v", neighbors.Validations, err)
	}
	reject(native, reopened, cells("B2", 14.5))
	reject(native, reopened, xlsx.Operation{Type: "paste_range", Sheet: sheet, Range: "B2:B3",
		Cells: [][]xlsx.CellInput{{{Value: "13.75"}}, {{Value: 8.25}}}})
	saved, revision := documentBytes(t, native), reopened.Snapshot().Revision
	applyWorkbook(t, reopened, first)
	assertRule(reopened, "whole", "5", "$I$2", false)
	if _, err := reopened.RestoreHistory(revision+1, "office-qa", "undo"); err != nil || !bytes.Equal(saved, documentBytes(t, native)) {
		t.Fatalf("undo failed to restore native referenced rule bytes: %v", err)
	}
	applyWorkbook(t, reopened, xlsx.Operation{Type: "delete_data_validation", Sheet: sheet, Range: "B2:B3"})
	if _, err := reopened.RestoreHistory(revision+3, "office-qa", "undo"); err != nil || !bytes.Equal(saved, documentBytes(t, native)) {
		t.Fatalf("delete undo failed to restore native referenced rule bytes: %v", err)
	}
	if start != 1 {
		t.Fatalf("unexpected revision at initial document open: %d", start)
	}
}
