package xlsx

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestNativeValidationListFollowsSameSheetSource(t *testing.T) {
	book := excelize.NewFile()
	defer book.Close()
	file := filepath.Join(t.TempDir(), "Dropdown values.xlsx")
	for _, err := range []error{book.SetCellStr("Sheet1", "H2", "Choice one"), book.SetCellStr("Sheet1", "H3", "Choice, B"), book.SaveAs(file)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	session, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	apply := func(operations ...Operation) {
		t.Helper()
		if _, err := session.Apply(session.Snapshot().Revision, "human", operations); err != nil {
			t.Fatal(err)
		}
	}
	option := Operation{Type: "set_data_validation", Sheet: "Sheet1", Range: "A2:A4", Validation: &ValidationRule{Type: "list", SourceRange: "H2:H4"}}
	apply(option)
	read, err := session.ReadRange("Sheet1", "A2")
	if err != nil || len(read.Validations) != 1 || read.Validations[0].Formula1 != "$H$2:$H$4" {
		t.Fatal("native dropdown did not keep absolute reference", read, err)
	}
	apply(Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "A2", Value: "Choice, B"})
	apply(Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "A2", Value: "Changed"},
		Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "H3", Value: "Changed"})
	saved := session.Snapshot().Revision
	disk, _ := os.ReadFile(file)
	for _, input := range []Operation{
		{Type: "set_cell", Sheet: "Sheet1", Cell: "A3", Value: "Choice, B"},
		{Type: "set_formula", Sheet: "Sheet1", Cell: "H2", Formula: `"No"`},
		{Type: "set_data_validation", Sheet: "Sheet1", Range: "H2:H4", Validation: option.Validation},
	} {
		if _, err := session.Apply(saved, "ai", []Operation{input}); err == nil {
			t.Fatal("invalid dropdown operation was accepted", input)
		}
		got, _ := os.ReadFile(file)
		if session.Snapshot().Revision != saved || !bytes.Equal(disk, got) {
			t.Fatal("invalid operation changed workbook bytes")
		}
	}
	apply(Operation{Type: "delete_data_validation", Sheet: "Sheet1", Range: option.Range})
	apply(Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "A3", Value: "Anything after deletion"})
}

func TestNativeRangeListAcceptsCalcDefaultListOperands(t *testing.T) {
	for _, ref := range []string{"$H$2:$H$4", "$H$2:$J$2"} {
		rule := parseSupportedValidation("list", "between", ref, "0", true)
		if rule == nil || rule.SourceRange != ref {
			t.Fatalf("Calc's unused list operands changed the local reference %s", ref)
		}
	}
	for _, ref := range []string{"$A$1:$CW$1", "$H$2:$J$3"} {
		if parseSupportedValidation("list", "between", ref, "0", true) != nil {
			t.Fatalf("unsupported local dropdown extent %s", ref)
		}
	}
	if parseSupportedValidation("list", "between", "$H$2:$H$4", "7", true) != nil {
		t.Fatal("unknown secondary operand must stay outside the supported rule")
	}
}
