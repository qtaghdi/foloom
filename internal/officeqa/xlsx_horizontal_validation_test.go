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

func TestCalcResavesHorizontalValidationSources(t *testing.T) {
	executable := requireLibreOffice(t)
	const options = "Team's options"
	path := filepath.Join(t.TempDir(), "Horizontal dropdown.xlsx")
	file := excelize.NewFile()
	if _, err := file.NewSheet(options); err != nil {
		t.Fatal(err)
	}
	choices := []any{"North", "South", "West, Central"}
	other := []any{"East", "West, Central"}
	months := []any{"Jan", "Feb", "March"}
	for _, err := range []error{
		file.SetSheetRow(options, "A1", &choices), file.SetSheetRow(options, "A2", &other),
		file.SetSheetRow("Sheet1", "H2", &months),
		file.SetDefinedName(&excelize.DefinedName{Name: "ValidTeams", RefersTo: "'Team''s options'!$A$1:$C$1"}),
		file.SetDefinedName(&excelize.DefinedName{Name: "OtherTeams", RefersTo: "'Team''s options'!$A$2:$B$2"}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, stored := range []struct{ target, formula string }{{"B2:B5", "ValidTeams"}, {"A6:A8", "$H$2:$J$2"}} {
		rule := excelize.NewDataValidation(true)
		rule.Sqref, rule.Type, rule.Formula1 = stored.target, "list", stored.formula
		rule.ShowErrorMessage = true
		if err := file.AddDataValidation("Sheet1", rule); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	first := resaveWithLibreOffice(t, executable, path, "xlsx:Calc MS Excel 2007 XML")
	session := openWorkbook(t, first)
	for _, shape := range session.Snapshot().SheetDimensions {
		if shape.Name == "Sheet1" && shape.Rows < 8 {
			t.Fatalf("blank direct-list targets were omitted from preview: %+v", shape)
		}
	}
	validate := func(book *xlsx.Session, name, ref, direct string, values, directValues []string) {
		t.Helper()
		named, err := book.ReadRange("Sheet1", "B2")
		if err != nil || len(named.Validations) != 1 {
			t.Fatalf("read named rule failed: %+v %v", named.Validations, err)
		}
		item := named.Validations[0]
		if item.Formula1 != name || item.NamedList == nil || item.NamedList.Sheet != options ||
			item.NamedList.Range != ref || !slices.Equal(item.NamedList.Options, values) {
			t.Fatalf("unexpected named list: %+v", item.NamedList)
		}
		rangeRule, err := book.ReadRange("Sheet1", "A6")
		if err != nil || len(rangeRule.Validations) != 1 || rangeRule.Validations[0].Formula1 != direct {
			t.Fatalf("unexpected direct validation: %+v %v", rangeRule.Validations, err)
		}
		list := rangeRule.Validations[0].RangeList
		if list == nil || list.Sheet != "Sheet1" || list.Range != direct || !slices.Equal(list.Options, directValues) {
			t.Fatalf("unexpected direct source projection: %+v", list)
		}
	}
	validate(session, "ValidTeams", "$A$1:$C$1", "$H$2:$J$2", []string{"North", "South", "West, Central"}, []string{"Jan", "Feb", "March"})
	denied := func(ops ...xlsx.Operation) {
		t.Helper()
		revision := session.Snapshot().Revision
		before := documentBytes(t, first)
		if _, err := session.Apply(revision, "office-qa", ops); !errors.Is(err, xlsx.ErrDataValidation) {
			t.Fatalf("expected a validation refusal, got %v", err)
		}
		if revision != session.Snapshot().Revision || !bytes.Equal(before, documentBytes(t, first)) {
			t.Fatal("invalid horizontal list operation changed the XLSX or revision")
		}
	}
	denied(xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "B2", Value: "Outside"})
	denied(xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "A6", Value: "Outside"})
	denied(xlsx.Operation{Type: "set_formula", Sheet: options, Cell: "C1", Formula: "1+1"})
	denied(xlsx.Operation{Type: "set_formula", Sheet: "Sheet1", Cell: "J2", Formula: "1+1"})
	denied(
		xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "A6", Value: "March"},
		xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "J2", Value: "Apr"},
	)
	applyWorkbook(t, session, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "B3", Value: "West, Central"})
	if _, err := session.Apply(session.Snapshot().Revision, "office-qa", []xlsx.Operation{
		{Type: "set_cell", Sheet: "Sheet1", Cell: "B2", Value: "Central"},
		{Type: "set_cell", Sheet: options, Cell: "C1", Value: "Central"},
		{Type: "set_cell", Sheet: "Sheet1", Cell: "A6", Value: "Apr"},
		{Type: "set_cell", Sheet: "Sheet1", Cell: "J2", Value: "Apr"},
	}); err != nil {
		t.Fatal(err)
	}
	validate(session, "ValidTeams", "$A$1:$C$1", "$H$2:$J$2", []string{"North", "South", "Central"}, []string{"Jan", "Feb", "Apr"})

	before := xlsxZIPParts(t, documentBytes(t, first))
	applyWorkbook(t, session, xlsx.Operation{Type: "set_data_validation", Sheet: "Sheet1", Range: "B2:B5",
		Validation: &xlsx.ValidationRule{Type: "list", SourceName: "OtherTeams", AllowBlank: true}})
	applyWorkbook(t, session, xlsx.Operation{Type: "set_data_validation", Sheet: "Sheet1", Range: "A6:A8",
		Validation: &xlsx.ValidationRule{Type: "list", SourceRange: "H2:I2", AllowBlank: true}})
	after := xlsxZIPParts(t, documentBytes(t, first))
	if len(before) != len(after) {
		t.Fatal("rule edit changed package inventory")
	}
	for name, part := range before {
		if name != "xl/worksheets/sheet1.xml" && !bytes.Equal(part, after[name]) {
			t.Fatalf("rule edit touched unrelated XML part %s", name)
		}
	}

	reopened := openWorkbook(t, resaveWithLibreOffice(t, executable, first, "xlsx:Calc MS Excel 2007 XML"))
	validate(reopened, "OtherTeams", "$A$2:$B$2", "$H$2:$I$2", []string{"East", "West, Central"}, []string{"Jan", "Feb"})
	checkCell(t, reopened, "Sheet1", "A6", "Apr")
	checkCell(t, reopened, "Sheet1", "B2", "Central")
}
