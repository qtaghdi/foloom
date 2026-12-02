package officeqa

import (
	"bytes"
	"errors"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/xlsx"
	"github.com/xuri/excelize/v2"
)

func TestCalcResavesAbsoluteConditionalOperands(t *testing.T) {
	executable := requireLibreOffice(t)
	path := filepath.Join(t.TempDir(), "Conditional reference.xlsx")
	file := excelize.NewFile()
	for address, value := range map[string]any{
		"C2": 20, "C3": 30, "C4": 40, "C5": 50, "C6": 60,
		"F2": 20, "F3": 30, "F4": 40, "F5": 50, "F6": 60,
		"H2": 30, "H3": 50, "H4": 55, "K2": 46357,
	} {
		if err := file.SetCellValue("Sheet1", address, value); err != nil {
			t.Fatal(err)
		}
	}
	for _, input := range []struct{ target, operator, first, last, fill string }{
		{"C2:C6", ">=", "$H$2", "", "0022DD"},
		{"F2:F6", "between", "$H$2", "$H$3", "A1B2C3"},
		{"K2:K6", "<", "DATE(2026,12,3)", "", "5599FF"},
	} {
		style, err := file.NewConditionalStyle(&excelize.Style{Fill: excelize.Fill{Type: "pattern", Color: []string{input.fill}, Pattern: 1}})
		if err != nil {
			t.Fatal(err)
		}
		rule := excelize.ConditionalFormatOptions{Type: "cell", Criteria: input.operator, Format: &style, Value: input.first}
		if input.last != "" {
			rule.MinValue, rule.MaxValue = input.first, input.last
		}
		if err := file.SetConditionalFormat("Sheet1", input.target, []excelize.ConditionalFormatOptions{rule}); err != nil {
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
	book := openWorkbook(t, first)
	read := func(book *xlsx.Session, address, minCell, maxCell string) xlsx.EditableConditionalRule {
		t.Helper()
		value, err := book.ReadRange("Sheet1", address)
		if err != nil || len(value.ConditionalRules) != 1 {
			t.Fatalf("read conditional rule %s: %+v %v", address, value.ConditionalRules, err)
		}
		rule := value.ConditionalRules[0]
		if rule.MinimumCell != minCell || rule.MaximumCell != maxCell {
			t.Fatalf("unexpected conditional operand in %s: %+v", address, rule)
		}
		return rule
	}
	one := read(book, "C2", "$H$2", "")
	two := read(book, "F2", "$H$2", "$H$3")
	if one.Fill != "#0022DD" || two.Fill != "#A1B2C3" {
		t.Fatalf("Calc changed solid fills: %s %s", one.Fill, two.Fill)
	}
	for _, bad := range []string{"H2", "$H2", "$H$2:$H$3", "Sheet1!$H$2", "DATE(2026,12,3)", "$XFE$2"} {
		raw, revision := documentBytes(t, first), book.Snapshot().Revision
		op := xlsx.Operation{Type: "set_conditional_format", Sheet: "Sheet1", Range: "C2:C6", RulePriority: &one.ExistingPriority,
			Conditional: &xlsx.ConditionalRule{Operator: one.Operator, MinimumCell: bad, Fill: one.Fill}}
		if _, err := book.Apply(revision, "office-qa", []xlsx.Operation{op}); !errors.Is(err, xlsx.ErrConditionalFormatting) {
			t.Fatalf("accepted unsupported operand %q: %v", bad, err)
		}
		if book.Snapshot().Revision != revision || !bytes.Equal(raw, documentBytes(t, first)) {
			t.Fatal("conditional operand refusal changed the XLSX")
		}
	}
	before := documentBytes(t, first)
	beforeParts := xlsxZIPParts(t, before)
	update := xlsx.Operation{Type: "set_conditional_format", Sheet: "Sheet1", Range: "C2:C6", RulePriority: &one.ExistingPriority,
		Conditional: &xlsx.ConditionalRule{Operator: one.Operator, MinimumCell: "=$H$4", Fill: one.Fill}}
	applyWorkbook(t, book, update)
	if _, err := book.RestoreHistory(book.Snapshot().Revision, "office-qa", "undo"); err != nil || !bytes.Equal(before, documentBytes(t, first)) {
		t.Fatalf("conditional reference undo failed: %v", err)
	}
	applyWorkbook(t, book, update)
	minimum := 25.0
	applyWorkbook(t, book, xlsx.Operation{Type: "set_conditional_format", Sheet: "Sheet1", Range: "F2:F6", RulePriority: &two.ExistingPriority,
		Conditional: &xlsx.ConditionalRule{Operator: two.Operator, Minimum: &minimum, MaximumCell: "$H$3", Fill: two.Fill}})
	afterParts := xlsxZIPParts(t, documentBytes(t, first))
	const worksheet = "xl/worksheets/sheet1.xml"
	if len(beforeParts) != len(afterParts) {
		t.Fatal("conditional format edit changed the part inventory")
	}
	for name, part := range beforeParts {
		if name != worksheet && !bytes.Equal(part, afterParts[name]) {
			t.Fatalf("conditional format edit changed unrelated part %s", name)
		}
	}
	untouched := regexp.MustCompile(`<conditionalFormatting sqref="K2:K6">[^<]*(?:<[^>]+>[^<]*)*?</conditionalFormatting>`)
	original := untouched.Find(beforeParts[worksheet])
	if !bytes.Contains(original, []byte("DATE(2026,12,3)")) || !bytes.Equal(original, untouched.Find(afterParts[worksheet])) {
		t.Fatal("nearby formula-backed rule changed")
	}
	reopened := openWorkbook(t, resaveWithLibreOffice(t, executable, first, "xlsx:Calc MS Excel 2007 XML"))
	read(reopened, "C2", "$H$4", "")
	mixed := read(reopened, "F2", "", "$H$3")
	if mixed.Minimum == nil || *mixed.Minimum != 25 || mixed.Fill != two.Fill {
		t.Fatalf("mixed threshold did not survive Calc: %+v", mixed)
	}
	checkCell(t, reopened, "Sheet1", "H4", "55")
}
