package officeqa

import (
	"bytes"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/xlsx"
	"github.com/xuri/excelize/v2"
)

func TestCalcResavesAbsoluteValidationOperands(t *testing.T) {
	executable := requireLibreOffice(t)
	path := filepath.Join(t.TempDir(), "Validation references.xlsx")
	const sheet = "Sheet1"
	file := excelize.NewFile()
	for cell, value := range map[string]any{"D1": 5, "D2": 10, "A2": 6, "B2": "blue", "C2": 5.5} {
		if err := file.SetCellValue(sheet, cell, value); err != nil {
			t.Fatal(err)
		}
	}
	stop := "stop"
	for _, validation := range []excelize.DataValidation{
		{Type: "whole", Operator: "between", Formula1: "$D$1", Formula2: "$D$2", ErrorStyle: &stop, ShowErrorMessage: true, Sqref: "A2:A4"},
		{Type: "decimal", Operator: "greaterThanOrEqual", Formula1: "$D$1", ErrorStyle: &stop, ShowErrorMessage: true, Sqref: "C2:C4"},
		{Type: "list", Formula1: `"blue,green"`, ShowErrorMessage: true, Sqref: "B2"},
	} {
		if err := file.AddDataValidation(sheet, &validation); err != nil {
			t.Fatal(err)
		}
	}
	style, err := file.NewConditionalStyle(&excelize.Style{Fill: excelize.Fill{Type: "pattern", Color: []string{"008800"}, Pattern: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if err := file.SetConditionalFormat(sheet, "A2:A4", []excelize.ConditionalFormatOptions{{Type: "cell", Criteria: ">", Value: "0", Format: &style}}); err != nil {
		t.Fatal(err)
	}
	if err := file.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	first := resaveWithLibreOffice(t, executable, path, "xlsx:Calc MS Excel 2007 XML")
	book := openWorkbook(t, first)
	read := func(book *xlsx.Session) xlsx.Range {
		t.Helper()
		result, err := book.ReadRange(sheet, "A2:C4")
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	before := read(book)
	if len(before.Validations) != 3 || len(before.ConditionalRules) != 1 {
		t.Fatalf("Calc native rules missing: %+v", before)
	}
	containsWholeReference := false
	for _, validation := range before.Validations {
		if validation.Range == "A2:A4" && validation.Type == "whole" && validation.Formula1 == "$D$1" && validation.Formula2 == "$D$2" {
			containsWholeReference = true
		}
	}
	if !containsWholeReference {
		t.Fatalf("Calc changed the fixed operands: %+v", before.Validations)
	}
	cell := func(address string, value any) xlsx.Operation {
		return xlsx.Operation{Type: "set_cell", Sheet: sheet, Cell: address, Value: value}
	}
	refuse := func(operations ...xlsx.Operation) {
		t.Helper()
		prior, raw := book.Snapshot(), documentBytes(t, first)
		if _, err := book.Apply(prior.Revision, "office-qa", operations); !errors.Is(err, xlsx.ErrDataValidation) {
			t.Fatalf("accepted unsupported or invalid edit %+v: %v", operations, err)
		}
		if !bytes.Equal(raw, documentBytes(t, first)) || !reflect.DeepEqual(prior, book.Snapshot()) {
			t.Fatal("stopped validation changed the saved file or session")
		}
	}
	apply := func(operations ...xlsx.Operation) {
		t.Helper()
		revision := book.Snapshot().Revision
		if saved, err := book.Apply(revision, "office-qa", operations); err != nil || saved.Revision != revision+1 {
			t.Fatalf("could not save valid batch %+v: %+v %v", operations, saved, err)
		}
	}
	refuse(cell("A2", 11), cell("B2", "green"))
	refuse(cell("A2", 7.5))
	refuse(cell("B2", "red"))
	refuse(cell("A2", 6), cell("D1", "5"))
	refuse(cell("A2", 6), cell("D1", nil))
	refuse(cell("A2", 6), cell("D1", true))
	refuse(xlsx.Operation{Type: "set_formula", Sheet: sheet, Cell: "D1", Formula: "=1+4"}, cell("A2", 6))
	refuse(cell("D1", 15), cell("A2", 11))
	refuse(xlsx.Operation{Type: "delete_data_validation", Sheet: sheet, Range: "A2:A3"})
	apply(cell("A2", 11), cell("D2", 12))
	apply(cell("D1", 6), cell("C2", 6.25))
	refuse(cell("A2", 11), cell("D2", 10))
	refuse(cell("C2", 5.75))
	reopened := openWorkbook(t, resaveWithLibreOffice(t, executable, first, "xlsx:Calc MS Excel 2007 XML"))
	for address, value := range map[string]string{"A2": "11", "B2": "blue", "C2": "6.25", "D1": "6", "D2": "12"} {
		checkCell(t, reopened, sheet, address, value)
	}
	after := read(reopened)
	if !reflect.DeepEqual(before.Validations, after.Validations) || !reflect.DeepEqual(before.ConditionalRules, after.ConditionalRules) {
		t.Fatalf("Calc resave changed validation or conditional formatting: before %+v %+v; after %+v %+v", before.Validations, before.ConditionalRules, after.Validations, after.ConditionalRules)
	}
	removed, err := reopened.Apply(reopened.Snapshot().Revision, "office-qa", []xlsx.Operation{
		{Type: "delete_data_validation", Sheet: sheet, Range: "A2:A4"},
	})
	if err != nil {
		t.Fatal(err)
	}
	afterDelete := read(reopened)
	if len(afterDelete.Validations) != 2 || !reflect.DeepEqual(afterDelete.ConditionalRules, before.ConditionalRules) {
		t.Fatalf("deleting the exact imported range affected adjacent rules: %+v", afterDelete)
	}
	if _, err := reopened.RestoreHistory(removed.Revision, "office-qa", "undo"); err != nil {
		t.Fatal(err)
	}
	if restored := read(reopened); !reflect.DeepEqual(restored.Validations, before.Validations) {
		t.Fatalf("undo failed to restore Calc's imported rule: %+v", restored.Validations)
	}
}
