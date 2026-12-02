package officeqa

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/xlsx"
	"github.com/xuri/excelize/v2"
)

func TestCalcResavesSheetScopedValidationName(t *testing.T) {
	executable := requireLibreOffice(t)
	const localSheet, otherSheet, globalSource = "Local Entry", "Other", "Values"
	source := filepath.Join(t.TempDir(), "Scoped dropdown.xlsx")
	author := excelize.NewFile()
	if err := author.SetSheetName("Sheet1", localSheet); err != nil {
		t.Fatal(err)
	}
	for _, sheet := range []string{otherSheet, globalSource} {
		if _, err := author.NewSheet(sheet); err != nil {
			t.Fatal(err)
		}
	}
	for _, input := range []struct{ sheet, cell, text string }{
		{localSheet, "H1", "Local A"}, {localSheet, "H2", "Local B"},
		{localSheet, "J2", "Left"}, {localSheet, "K2", "Right"},
		{globalSource, "A1", "Global A"}, {globalSource, "A2", "Global B"},
		{otherSheet, "C6", "Unrelated"},
	} {
		if err := author.SetCellStr(input.sheet, input.cell, input.text); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []excelize.DefinedName{
		{Name: "TeamChoices", RefersTo: "Values!$A$1:$A$2"},
		{Name: "TeamChoices", RefersTo: "'Local Entry'!$H$1:$H$2", Scope: localSheet},
		{Name: "LocalOnly", RefersTo: "'Local Entry'!$J$2:$K$2", Scope: localSheet},
	} {
		if err := author.SetDefinedName(&name); err != nil {
			t.Fatal(err)
		}
	}
	for _, sheet := range []string{localSheet, otherSheet} {
		rule := excelize.NewDataValidation(false)
		rule.Sqref, rule.Type, rule.Formula1, rule.ShowErrorMessage = "B2:B3", "list", "TeamChoices", true
		if err := author.AddDataValidation(sheet, rule); err != nil {
			t.Fatal(err)
		}
	}
	if err := author.SaveAs(source); err != nil {
		t.Fatal(err)
	}
	if err := author.Close(); err != nil {
		t.Fatal(err)
	}

	const filter = "xlsx:Calc MS Excel 2007 XML"
	native := resaveWithLibreOffice(t, executable, source, filter)
	book := openWorkbook(t, native)
	assertRule := func(book *xlsx.Session, sheet, formula, name, srcSheet, ref string, allowBlank bool, options ...string) {
		t.Helper()
		result, err := book.ReadRange(sheet, "B2:B3")
		if err != nil || len(result.Validations) != 1 {
			t.Fatalf("expected one rule on %s: %+v %v", sheet, result.Validations, err)
		}
		rule := result.Validations[0]
		model := rule.NamedList
		// Calc may write a name local to this sheet with or without its
		// sheet qualifier. Both spellings must still resolve to this source.
		localFormula := "'" + strings.ReplaceAll(sheet, "'", "''") + "'!" + name
		correctFormula := rule.Formula1 == formula || formula == localFormula && rule.Formula1 == name
		if !correctFormula || rule.Type != "list" || !rule.ShowErrorMessage || rule.AllowBlank != allowBlank ||
			model == nil || model.Name != name || model.Sheet != srcSheet ||
			model.Range != ref || !slices.Equal(model.Options, options) {
			t.Fatalf("unexpected rule on %s: %+v (%+v)", sheet, rule, model)
		}
	}
	assertRule(book, localSheet, "'Local Entry'!TeamChoices", "TeamChoices", localSheet, "$H$1:$H$2", false, "Local A", "Local B")
	assertRule(book, otherSheet, "TeamChoices", "TeamChoices", globalSource, "$A$1:$A$2", false, "Global A", "Global B")
	denied := func(operation xlsx.Operation) {
		t.Helper()
		before, revision := documentBytes(t, native), book.Snapshot().Revision
		if _, err := book.Apply(revision, "office-qa", []xlsx.Operation{operation}); !errors.Is(err, xlsx.ErrDataValidation) {
			t.Fatalf("expected rule failure on %s: %v", operation.Sheet, err)
		}
		if book.Snapshot().Revision != revision || !bytes.Equal(before, documentBytes(t, native)) {
			t.Fatal("a rejected named input changed the file or revision")
		}
	}
	set := func(sheet, cell, input string) xlsx.Operation {
		return xlsx.Operation{Type: "set_cell", Sheet: sheet, Cell: cell, Value: input}
	}
	denied(set(localSheet, "B2", "Global A"))
	denied(set(otherSheet, "B2", "Local A"))
	applyWorkbook(t, book, set(otherSheet, "B2", "Global A"))
	if _, err := book.Apply(book.Snapshot().Revision, "office-qa", []xlsx.Operation{
		set(localSheet, "B2", "Local C"), set(localSheet, "H2", "Local C"),
	}); err != nil {
		t.Fatal(err)
	}
	assertRule(book, localSheet, "'Local Entry'!TeamChoices", "TeamChoices", localSheet, "$H$1:$H$2", false, "Local A", "Local C")

	replace := xlsx.Operation{Type: "set_data_validation", Sheet: localSheet, Range: "B2:B3",
		Validation: &xlsx.ValidationRule{Type: "list", SourceName: "LocalOnly", AllowBlank: true}}
	unsupported := replace
	unsupported.Sheet = otherSheet
	denied(unsupported)
	original := documentBytes(t, native)
	applyWorkbook(t, book, replace)
	assertRule(book, localSheet, "LocalOnly", "LocalOnly", localSheet, "$J$2:$K$2", true, "Left", "Right")
	before, after := xlsxZIPParts(t, original), xlsxZIPParts(t, documentBytes(t, native))
	if len(before) != len(after) || bytes.Equal(before["xl/worksheets/sheet1.xml"], after["xl/worksheets/sheet1.xml"]) {
		t.Fatal("rule replacement changed the part inventory or missed the worksheet")
	}
	for name, data := range before {
		if name != "xl/worksheets/sheet1.xml" && !bytes.Equal(data, after[name]) {
			t.Fatalf("rule replacement changed unrelated part %s", name)
		}
	}
	if _, err := book.RestoreHistory(book.Snapshot().Revision, "office-qa", "undo"); err != nil || !bytes.Equal(original, documentBytes(t, native)) {
		t.Fatalf("rule undo did not restore exact imported bytes: %v", err)
	}
	applyWorkbook(t, book, replace)
	replacement := documentBytes(t, native)
	applyWorkbook(t, book, xlsx.Operation{Type: "delete_data_validation", Sheet: localSheet, Range: "B2:B3"})
	if _, err := book.RestoreHistory(book.Snapshot().Revision, "office-qa", "undo"); err != nil || !bytes.Equal(replacement, documentBytes(t, native)) {
		t.Fatalf("rule removal undo did not restore exact bytes: %v", err)
	}
	denied(set(localSheet, "B2", "Local C"))
	applyWorkbook(t, book, set(localSheet, "B2", "Right"))

	finalCopy := resaveWithLibreOffice(t, executable, native, filter)
	reopened := openWorkbook(t, finalCopy)
	assertRule(reopened, localSheet, "'Local Entry'!LocalOnly", "LocalOnly", localSheet, "$J$2:$K$2", true, "Left", "Right")
	assertRule(reopened, otherSheet, "TeamChoices", "TeamChoices", globalSource, "$A$1:$A$2", false, "Global A", "Global B")
	checkCell(t, reopened, localSheet, "B2", "Right")
	checkCell(t, reopened, otherSheet, "B2", "Global A")
	checkCell(t, reopened, otherSheet, "C6", "Unrelated")
	beforeResaved, revision := documentBytes(t, finalCopy), reopened.Snapshot().Revision
	if _, err := reopened.Apply(revision, "office-qa", []xlsx.Operation{
		set(localSheet, "B2", "Global A"),
	}); !errors.Is(err, xlsx.ErrDataValidation) || reopened.Snapshot().Revision != revision ||
		!bytes.Equal(beforeResaved, documentBytes(t, finalCopy)) {
		t.Fatalf("the resaved local stop rule didn't reject an unrelated option without a write: %v", err)
	}
	applyWorkbook(t, reopened, xlsx.Operation{Type: "set_cell", Sheet: localSheet, Cell: "B2"})
	checkCell(t, reopened, localSheet, "B2", "")
}
