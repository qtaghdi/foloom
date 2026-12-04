package xlsx

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestValidationRuleTransactions(t *testing.T) {
	file := filepath.Join(t.TempDir(), "rule fixture.xlsx")
	original, err := os.ReadFile("../../../testdata/xlsx/compatibility/feature-rich.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, original, 0600); err != nil {
		t.Fatal(err)
	}
	session, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	initial := session.Snapshot()
	sheet := "Compatibility"
	rule := Operation{Type: "set_data_validation", Sheet: sheet, Range: "X2:X3", Validation: &ValidationRule{Type: "list", Options: []string{"A & B", "검토", "C &copy;"}, AllowBlank: true}}
	saved, err := session.Apply(initial.Revision, "human", []Operation{rule})
	if err != nil || saved.Revision != initial.Revision+1 {
		t.Fatalf("create rule: %+v %v", saved, err)
	}
	created, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	assertOtherPartsEqual(t, original, created, "xl/worksheets/sheet1.xml")
	read, err := session.ReadRange(sheet, "X2:X3")
	if err != nil || len(read.Validations) != 1 || read.Validations[0].Formula1 != `"A & B,검토,C &copy;"` {
		t.Fatalf("reopened rule: %+v %v", read.Validations, err)
	}
	bad := []Operation{{Type: "set_cell", Sheet: sheet, Cell: "Z1", Value: "leave unchanged"}, {Type: "paste_range", Sheet: sheet, Range: "X2:X3", Cells: [][]CellInput{{{Value: "검토"}}, {{Value: "invalid"}}}}}
	if _, err = session.Apply(saved.Revision, "ai", bad); !errors.Is(err, ErrDataValidation) {
		t.Fatalf("invalid batch: %v", err)
	}
	unchanged, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(created, unchanged) || session.Snapshot().Revision != saved.Revision {
		t.Fatalf("rejected batch changed saved workbook: %v", err)
	}
	if _, err = session.Apply(initial.Revision, "ai", []Operation{rule}); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("expected stale revision conflict: %v", err)
	}
	overlapping := rule
	overlapping.Range = "X3:X4"
	if _, err = session.Apply(saved.Revision, "ai", []Operation{overlapping}); !errors.Is(err, ErrDataValidation) {
		t.Fatalf("expected overlap rejection: %v", err)
	}

	minimum, maximum := float64(1), float64(5)
	rule.Validation = &ValidationRule{Type: "whole", Operator: "between", Minimum: &minimum, Maximum: &maximum}
	updated, err := session.Apply(saved.Revision, "ai", []Operation{rule})
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{3.5, "3", true} {
		if _, err = session.Apply(updated.Revision, "human", []Operation{{Type: "set_cell", Sheet: sheet, Cell: "X2", Value: value}}); !errors.Is(err, ErrDataValidation) {
			t.Fatalf("accepted %T %v for whole rule: %v", value, value, err)
		}
	}
	accepted, err := session.Apply(updated.Revision, "human", []Operation{{Type: "set_cell", Sheet: sheet, Cell: "X2", Value: uint16(3)}})
	if err != nil {
		t.Fatal(err)
	}
	removed, err := session.Apply(accepted.Revision, "human", []Operation{{Type: "delete_data_validation", Sheet: sheet, Range: "X2:X3"}})
	if err != nil {
		t.Fatal(err)
	}
	restored, err := session.RestoreHistory(removed.Revision, "human", "undo")
	if err != nil || restored.Revision != removed.Revision+1 {
		t.Fatalf("undo: %+v %v", restored, err)
	}
	reopened, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	read, err = reopened.ReadRange(sheet, "X2:X3")
	if err != nil || len(read.Validations) != 1 || read.Validations[0].Type != "whole" || read.Rows[0][0].Value != "3" {
		t.Fatalf("restored rule: %+v %v", read, err)
	}
}

func TestValidationRulePreservesExtendedAndUnsupportedRules(t *testing.T) {
	source := []byte(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData/><conditionalFormatting sqref="C2"><cfRule type="cellIs" priority="1"/></conditionalFormatting><dataValidations count="1"><dataValidation type="custom" sqref="B2"><formula1>A1&gt;0</formula1></dataValidation></dataValidations><hyperlinks/></worksheet>`)
	rule := ValidationRule{Type: "list", Options: []string{"A"}}
	operation := Operation{Type: "set_data_validation", Range: "A1", Validation: &rule}
	edited, err := patchValidationWorksheet(source, operation, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(edited, []byte(`<dataValidations count="2"><dataValidation type="custom" sqref="B2"><formula1>A1&gt;0</formula1></dataValidation>`)) ||
		!bytes.Contains(edited, []byte(`<conditionalFormatting sqref="C2"><cfRule type="cellIs" priority="1"/></conditionalFormatting>`)) {
		t.Fatalf("unrelated rule changed: %s", edited)
	}
	operation.Range = "B2"
	if _, err := patchValidationWorksheet(edited, operation, nil); !errors.Is(err, ErrDataValidation) {
		t.Fatalf("custom rule mutation accepted: %v", err)
	}
	extended := bytes.Replace(source, []byte("</worksheet>"), []byte(`<extLst><x:dataValidations xmlns:x="http://schemas.microsoft.com/office/spreadsheetml/2009/9/main"/></extLst></worksheet>`), 1)
	operation.Range = "A1"
	if _, err := patchValidationWorksheet(extended, operation, nil); !errors.Is(err, ErrDataValidation) {
		t.Fatalf("extended rule mutation accepted: %v", err)
	}
}

func assertOtherPartsEqual(t *testing.T, before, after []byte, targets ...string) {
	t.Helper()
	load := func(data []byte) map[string]uint32 {
		archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		parts := make(map[string]uint32)
		for _, part := range archive.File {
			if !slices.Contains(targets, part.Name) {
				parts[part.Name] = part.CRC32
			}
		}
		return parts
	}
	if !reflect.DeepEqual(load(before), load(after)) {
		t.Fatal("unrelated ZIP parts changed")
	}
}

func TestCalcValidationDefaultOperandsPreserveRuleMeaning(t *testing.T) {
	for _, tc := range []struct {
		name, kind, operator, first, second string
		allowed, denied                     any
	}{
		{"literal list", "list", "between", `"Blue,Red"`, "0", "Blue", "Other"},
		{"literal list without padding", "list", "", `"Blue,Red"`, "", "Red", "Other"},
		{"whole minimum", "whole", "greaterThanOrEqual", "2", "0", 2, 1},
		{"decimal equality", "decimal", "equal", "1.25", "0", 1.25, 1.5},
		{"zero comparison", "decimal", "equal", "0", "0", 0, 1},
		{"between uses zero", "decimal", "between", "-1", "0", 0, 1},
		{"not between uses zero", "whole", "notBetween", "-2", "0", 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rule := parseSupportedValidation(tc.kind, tc.operator, tc.first, tc.second, true)
			if rule == nil || !rule.accepts(CellChange{Value: tc.allowed}) ||
				rule.accepts(CellChange{Value: tc.denied}) || !rule.accepts(CellChange{}) {
				t.Fatalf("rule lost meaning after Calc serialization: %+v", rule)
			}
		})
	}
	for _, tc := range []struct{ kind, op, first, second string }{
		{"list", "between", `"Blue,Red"`, "3"},
		{"list", "equal", `"Blue,Red"`, "0"},
		{"whole", "greaterThanOrEqual", "2", "3"},
		{"whole", "between", "1", ""},
		{"whole", "equal", "SUM(A1:A3)", "0"},
	} {
		if rule := parseSupportedValidation(tc.kind, tc.op, tc.first, tc.second, false); rule != nil {
			t.Fatalf("unsupported rule became writable: %+v", tc)
		}
	}
}

func TestImportedNumericValidationRecognizesOnlyFixedLocalOperands(t *testing.T) {
	rule := parseSupportedValidation("decimal", "lessThan", "=$d$2", "0", true)
	if rule == nil || !rule.AllowBlank || rule.Operator != "lessThan" || rule.MinimumCell != "$D$2" || rule.MaximumCell != "" || rule.Maximum != nil {
		t.Fatalf("unexpected fixed local validation: %+v", rule)
	}
	rule = parseSupportedValidation("whole", "", "$D$1", "10", false)
	if rule == nil || rule.Operator != "between" || rule.Maximum == nil || *rule.Maximum != 10 {
		t.Fatalf("unexpected mixed reference and literal: %+v", rule)
	}
	for _, operand := range []string{"D1", "D$1", "$D1", "'Sheet1'!$D$1", "[book.xlsx]Sheet1!$D$1", "$D$1:$D$2", "$D$1+1", "SUM($D$1)", "$XFE$1"} {
		if rule := parseSupportedValidation("whole", "between", operand, "$D$2", false); rule != nil {
			t.Errorf("recognized unsupported operand %q", operand)
		}
	}
}

func TestNativeDateValidationAcceptsLiteralSerialsAndFixedLocalBounds(t *testing.T) {
	rule := nativeDateValidation("lessThan", "=45351.5", "0", false)
	if rule == nil || !rule.accepts(CellChange{Value: 45351.25}) || rule.accepts(CellChange{Value: 45351.5}) {
		t.Fatalf("fractional date bounds changed meaning: %+v", rule)
	}
	mixed := nativeDateValidation("between", "43830", "=$x$9", false)
	if mixed == nil || mixed.Minimum == nil || *mixed.Minimum != 43830 || mixed.MaximumCell != "$X$9" {
		t.Fatalf("same-sheet DATE boundary was lost: %+v", mixed)
	}
	for _, formula := range []string{"DATE(2024,2,29)", "B$9", "'Other'!$B$9", "$B$9+1", "$B$9:$B$10", "0x1p2", "45_351", "NaN", "-Inf"} {
		if parsed := nativeDateValidation("greaterThan", formula, "", false); parsed != nil {
			t.Fatalf("unsupported date limit %q was accepted: %+v", formula, parsed)
		}
	}
}
