package officeqa

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/xlsx"
	"github.com/xuri/excelize/v2"
)

func TestCalcResavesIndependentPivotReportsAndRules(t *testing.T) {
	executable := requireLibreOffice(t)
	source := filepath.Join(t.TempDir(), "Calc compatibility.xlsx")
	createCalcWorkbook(t, source)
	book := openWorkbook(t, source)
	pivot := func(sheet string) *xlsx.PivotSpec {
		return &xlsx.PivotSpec{OutputSheet: sheet, Rows: 1, Columns: 2, Values: 3, Aggregate: "sum"}
	}
	applyWorkbook(t, book, xlsx.Operation{Type: "create_pivot", Sheet: "Sheet1", TableName: "Sales", Pivot: pivot("Named")})
	applyWorkbook(t, book, xlsx.Operation{Type: "create_pivot", Sheet: "Sheet1", Range: "A1:C3", Pivot: pivot("Fixed")})
	applyWorkbook(t, book, xlsx.Operation{Type: "resize_table", Sheet: "Sheet1", TableName: "Sales", Range: "A1:C4"})
	applyWorkbook(t, book, xlsx.Operation{Type: "set_data_validation", Sheet: "Rules", Range: "A2:A4",
		Validation: &xlsx.ValidationRule{Type: "list", SourceRange: "H2:H3"}})
	minimum, maximum := 5.0, 25.0
	applyWorkbook(t, book, xlsx.Operation{Type: "set_data_validation", Sheet: "Rules", Range: "D2:D4",
		Validation: &xlsx.ValidationRule{Type: "whole", Operator: "between", Minimum: &minimum, Maximum: &maximum}})
	for index, fill := range []string{"#D0E0F0", "#C6EFCE"} {
		priority := index + 1
		applyWorkbook(t, book, xlsx.Operation{Type: "set_conditional_format", Sheet: "Rules", Range: "C2:C4",
			Conditional: &xlsx.ConditionalRule{Operator: "between", Minimum: &minimum, Maximum: &maximum, Fill: fill, Priority: &priority}})
	}
	checkCell(t, book, "Named", "D5", "39")
	checkCell(t, book, "Fixed", "D5", "39")
	checkCell(t, book, "Rules", "F2", "")

	resaved := resaveWithLibreOffice(t, executable, source, "xlsx:Calc MS Excel 2007 XML")
	imported := openWorkbook(t, resaved)
	checkCell(t, imported, "Named", "D6", "69")
	checkCell(t, imported, "Fixed", "D5", "39")
	formula := checkCell(t, imported, "Rules", "F2", "69")
	if formula.Formula != "SUM(Sales[Units])" {
		t.Fatalf("structured formula not preserved: %+v", formula)
	}
	verifyNativePivotFields(t, resaved)
	rules, err := imported.ReadRange("Rules", "A2:F4")
	hasList := slices.ContainsFunc(rules.Validations, func(v xlsx.DataValidation) bool {
		return v.Range == "A2:A4" && v.Type == "list" && v.Formula1 == "$H$2:$H$3"
	})
	hasInteger := slices.ContainsFunc(rules.Validations, func(v xlsx.DataValidation) bool {
		return v.Range == "D2:D4" && v.Type == "whole" && v.Formula1 == "5" && v.Formula2 == "25"
	})
	if err != nil || len(rules.Validations) != 2 || !hasList || !hasInteger {
		t.Fatalf("expected saved Calc validations: %+v %v", rules.Validations, err)
	}
	var fills []string
	for _, rule := range rules.ConditionalRules {
		fills = append(fills, rule.Fill)
	}
	if !reflect.DeepEqual(fills, []string{"#D0E0F0", "#C6EFCE"}) {
		t.Fatalf("Calc changed the order or fills of the overlapping conditions: %v", fills)
	}
	before, revision := documentBytes(t, resaved), imported.Snapshot().Revision
	beforeReportParts := pivotParts(t, before)
	for _, op := range []xlsx.Operation{
		{Type: "refresh_pivot", Sheet: "Named"},
		{Type: "set_cell", Sheet: "Rules", Cell: "A2", Value: "outside list"},
		{Type: "set_cell", Sheet: "Rules", Cell: "D2", Value: "26"},
	} {
		_, err := imported.Apply(revision, "office-qa", []xlsx.Operation{op})
		if err == nil || op.Type == "set_cell" && !errors.Is(err, xlsx.ErrDataValidation) {
			t.Fatalf("%s unexpectedly accepted for Calc output", op.Type)
		}
		if imported.Snapshot().Revision != revision || !bytes.Equal(before, documentBytes(t, resaved)) {
			t.Fatalf("%s changed the rejected candidate", op.Type)
		}
	}
	applyWorkbook(t, imported, xlsx.Operation{Type: "set_cell", Sheet: "Rules", Cell: "A2", Value: "South"})
	after := documentBytes(t, resaved)
	if !reflect.DeepEqual(beforeReportParts, pivotParts(t, after)) {
		t.Fatal("cell edit changed native Calc reports or caches")
	}
	marker := openWorkbook(t, resaved)
	checkCell(t, marker, "Rules", "A2", "South")
	checkCell(t, marker, "Named", "D6", "69")
	checkCell(t, marker, "Fixed", "D5", "39")
	savedRules, err := marker.ReadRange("Rules", "A2:F4")
	if err != nil || !reflect.DeepEqual(rules.Validations, savedRules.Validations) ||
		!reflect.DeepEqual(rules.ConditionalRules, savedRules.ConditionalRules) {
		t.Fatalf("related and independent rules changed after the cell write: %v", err)
	}
}

func verifyNativePivotFields(t *testing.T, filename string) {
	t.Helper()
	native, err := excelize.OpenFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	defer native.Close()
	for _, sheet := range []string{"Named", "Fixed"} {
		pivots, err := native.GetPivotTables(sheet)
		if err != nil || len(pivots) != 1 || len(pivots[0].Data) != 1 || pivots[0].Data[0].Subtotal != "Sum" {
			t.Fatalf("%s native report metadata: %+v %v", sheet, pivots, err)
		}
	}
}

func pivotParts(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	result := make(map[string][]byte)
	for _, part := range archive.File {
		if !strings.HasPrefix(part.Name, "xl/pivotCache/") && !strings.HasPrefix(part.Name, "xl/pivotTables/") {
			continue
		}
		reader, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, readErr := io.ReadAll(reader)
		closeErr := reader.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("read pivot component %s: %v, %v", part.Name, readErr, closeErr)
		}
		result[part.Name] = content
	}
	if len(result) == 0 {
		t.Fatal("native pivot components are missing")
	}
	return result
}

func createCalcWorkbook(t *testing.T, source string) {
	t.Helper()
	file := excelize.NewFile()
	defer file.Close()
	for _, sheet := range []string{"Named", "Fixed", "Rules"} {
		if _, err := file.NewSheet(sheet); err != nil {
			t.Fatal(err)
		}
	}
	for i, row := range [][]any{
		{"Team", "Region", "Units"}, {"A", "East", 12}, {"B", "West", 27}, {"C", "East", 30},
	} {
		address, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := file.SetSheetRow("Sheet1", address, &row); err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range []error{
		file.AddTable("Sheet1", &excelize.Table{Range: "A1:C3", Name: "Sales"}),
		file.SetCellStr("Rules", "H2", "North"), file.SetCellStr("Rules", "H3", "South"),
		file.SetCellInt("Rules", "C2", 12), file.SetCellFormula("Rules", "F2", "SUM(Sales[Units])"),
		file.SaveAs(source),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func openWorkbook(t *testing.T, filename string) *xlsx.Session {
	t.Helper()
	session, err := xlsx.Open(filename)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func applyWorkbook(t *testing.T, book *xlsx.Session, op xlsx.Operation) {
	t.Helper()
	if _, err := book.Apply(book.Snapshot().Revision, "office-qa", []xlsx.Operation{op}); err != nil {
		t.Fatalf("%s: %v", op.Type, err)
	}
}

func checkCell(t *testing.T, book *xlsx.Session, sheet, address, want string) xlsx.Cell {
	t.Helper()
	cell, err := book.ReadRange(sheet, address)
	if err != nil || len(cell.Rows) != 1 || len(cell.Rows[0]) != 1 || cell.Rows[0][0].Value != want {
		t.Fatalf("%s!%s wanted %q: %+v %v", sheet, address, want, cell.Rows, err)
	}
	return cell.Rows[0][0]
}
