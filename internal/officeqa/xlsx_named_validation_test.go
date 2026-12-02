package officeqa

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/xlsx"
	"github.com/xuri/excelize/v2"
)

func TestCalcResavedWorkbookNameValidation(t *testing.T) {
	executable := requireLibreOffice(t)
	const options = "Team's options"
	source := filepath.Join(t.TempDir(), "Named dropdown.xlsx")
	author := excelize.NewFile()
	if _, err := author.NewSheet(options); err != nil {
		t.Fatal(err)
	}
	for address, value := range map[string]string{"A1": "North", "A2": "South", "A3": "West", "B1": "East", "B2": "West"} {
		if err := author.SetCellStr(options, address, value); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []excelize.DefinedName{
		{Name: "ValidTeams", RefersTo: "'Team''s options'!$A$1:$A$3"},
		{Name: "OtherTeams", RefersTo: "'Team''s options'!$B$1:$B$2"},
		{Name: "ComputedTeams", RefersTo: "OFFSET('Team''s options'!$A$1,0,0,3,1)"},
		{Name: "RelativeTeams", RefersTo: "'Team''s options'!A1:A3"},
	} {
		if err := author.SetDefinedName(&name); err != nil {
			t.Fatal(err)
		}
	}
	existing := excelize.NewDataValidation(true)
	existing.Sqref, existing.Type, existing.Formula1 = "B2:B5", "list", "ValidTeams"
	existing.ShowErrorMessage = true
	if err := author.AddDataValidation("Sheet1", existing); err != nil {
		t.Fatal(err)
	}
	if err := author.SaveAs(source); err != nil {
		t.Fatal(err)
	}
	if err := author.Close(); err != nil {
		t.Fatal(err)
	}
	resaved := resaveWithLibreOffice(t, executable, source, "xlsx:Calc MS Excel 2007 XML")
	book := openWorkbook(t, resaved)
	for _, dimensions := range book.Snapshot().SheetDimensions {
		if dimensions.Name == "Sheet1" && (dimensions.Rows < 5 || dimensions.Columns < 2) {
			t.Fatalf("blank imported validation target was omitted from preview: %+v", dimensions)
		}
	}
	assertRule := func(book *xlsx.Session, name, bounds string, values []string) {
		t.Helper()
		result, err := book.ReadRange("Sheet1", "B2:B5")
		if err != nil || len(result.Validations) != 1 {
			t.Fatalf("read imported validation: %+v %v", result.Validations, err)
		}
		validation := result.Validations[0]
		named := validation.NamedList
		if validation.Formula1 != name || named == nil || named.Name != name || named.Sheet != options || named.Range != bounds || !slices.Equal(named.Options, values) {
			t.Fatalf("wrong named rule: %+v (%+v)", validation, named)
		}
	}
	assertRule(book, "ValidTeams", "$A$1:$A$3", []string{"North", "South", "West"})
	assertRejected := func(ops ...xlsx.Operation) {
		t.Helper()
		before, rev := documentBytes(t, resaved), book.Snapshot().Revision
		if _, err := book.Apply(rev, "office-qa", ops); !errors.Is(err, xlsx.ErrDataValidation) {
			t.Fatalf("wanted validation failure: %v", err)
		}
		if book.Snapshot().Revision != rev || !bytes.Equal(before, documentBytes(t, resaved)) {
			t.Fatal("refused named rule changed bytes or revision")
		}
	}
	assertRejected(xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "B2", Value: "Invalid"})
	assertRejected(xlsx.Operation{Type: "set_formula", Sheet: options, Cell: "A1", Formula: "1+1"})
	assertRejected(
		xlsx.Operation{Type: "set_cell", Sheet: options, Cell: "A1", Value: "Central"},
		xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "B2", Value: "North"},
	)
	if _, err := book.Apply(book.Snapshot().Revision, "office-qa", []xlsx.Operation{
		{Type: "set_cell", Sheet: "Sheet1", Cell: "B2", Value: "Central"},
		{Type: "set_cell", Sheet: options, Cell: "A1", Value: "Central"},
	}); err != nil {
		t.Fatal(err)
	}
	checkCell(t, book, "Sheet1", "B2", "Central")
	assertRule(book, "ValidTeams", "$A$1:$A$3", []string{"Central", "South", "West"})
	makeRule := func(name string) xlsx.Operation {
		return xlsx.Operation{Type: "set_data_validation", Sheet: "Sheet1", Range: "B2:B5",
			Validation: &xlsx.ValidationRule{Type: "list", SourceName: name, AllowBlank: true}}
	}
	assertRejected(makeRule("ComputedTeams"))
	assertRejected(makeRule("RelativeTeams"))
	assertRejected(makeRule("UnknownTeams"))
	before := documentBytes(t, resaved)
	applyWorkbook(t, book, makeRule("OtherTeams"))
	assertRule(book, "OtherTeams", "$B$1:$B$2", []string{"East", "West"})
	oldParts := xlsxZIPParts(t, before)
	newParts := xlsxZIPParts(t, documentBytes(t, resaved))
	if len(oldParts) != len(newParts) {
		t.Fatal("named rule replaced workbook parts")
	}
	for path, payload := range oldParts {
		if path != "xl/worksheets/sheet1.xml" && !bytes.Equal(payload, newParts[path]) {
			t.Fatalf("named rule changed unrelated part %s", path)
		}
	}
	if _, err := book.RestoreHistory(book.Snapshot().Revision, "office-qa", "undo"); err != nil || !bytes.Equal(before, documentBytes(t, resaved)) {
		t.Fatalf("cannot undo named validation exactly: %v", err)
	}
	applyWorkbook(t, book, makeRule("OtherTeams"))
	reopened := openWorkbook(t, resaveWithLibreOffice(t, executable, resaved, "xlsx:Calc MS Excel 2007 XML"))
	assertRule(reopened, "OtherTeams", "$B$1:$B$2", []string{"East", "West"})
}
