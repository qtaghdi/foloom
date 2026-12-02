package officeqa

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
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
	applyWorkbook(t, book, xlsx.Operation{Type: "set_data_validation", Sheet: "Rules", Range: "J2:J4",
		Validation: &xlsx.ValidationRule{Type: "list", Options: []string{"Blue & Gold", "Ada's", "C &copy;", "Literal &apos;", "Numeric &#39;"}}})
	threshold, equality := 2.0, 1.25
	applyWorkbook(t, book, xlsx.Operation{Type: "set_data_validation", Sheet: "Rules", Range: "K2:K4",
		Validation: &xlsx.ValidationRule{Type: "whole", Operator: "greaterThanOrEqual", Minimum: &threshold}})
	applyWorkbook(t, book, xlsx.Operation{Type: "set_data_validation", Sheet: "Rules", Range: "L2:L4",
		Validation: &xlsx.ValidationRule{Type: "decimal", Operator: "equal", Minimum: &equality}})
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
	rules, err := imported.ReadRange("Rules", "A2:L4")
	hasList := slices.ContainsFunc(rules.Validations, func(v xlsx.DataValidation) bool {
		return v.Range == "A2:A4" && v.Type == "list" && v.Formula1 == "$H$2:$H$3"
	})
	hasInteger := slices.ContainsFunc(rules.Validations, func(v xlsx.DataValidation) bool {
		return v.Range == "D2:D4" && v.Type == "whole" && v.Formula1 == "5" && v.Formula2 == "25"
	})
	hasRuleWithOptionalCalcPadding := func(address, kind, first string) bool {
		return slices.ContainsFunc(rules.Validations, func(v xlsx.DataValidation) bool {
			return v.Range == address && v.Type == kind && v.Formula1 == first && (v.Formula2 == "" || v.Formula2 == "0")
		})
	}
	if err != nil || len(rules.Validations) != 5 || !hasList || !hasInteger ||
		!hasRuleWithOptionalCalcPadding("J2:J4", "list", `"Blue & Gold,Ada's,C &copy;,Literal &apos;,Numeric &#39;"`) ||
		!hasRuleWithOptionalCalcPadding("K2:K4", "whole", "2") || !hasRuleWithOptionalCalcPadding("L2:L4", "decimal", "1.25") {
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
		{Type: "configure_pivot", Sheet: "Fixed", Pivot: &xlsx.PivotSpec{Rows: 2, Columns: 1, Values: 3, Aggregate: "count"}},
		{Type: "set_cell", Sheet: "Rules", Cell: "A2", Value: "outside list"},
		{Type: "set_cell", Sheet: "Rules", Cell: "D2", Value: "26"},
		{Type: "set_cell", Sheet: "Rules", Cell: "J2", Value: "Other"},
		{Type: "set_cell", Sheet: "Rules", Cell: "J2", Value: "C ©"},
		{Type: "set_cell", Sheet: "Rules", Cell: "K2", Value: 1},
		{Type: "set_cell", Sheet: "Rules", Cell: "L2", Value: 1.5},
	} {
		_, err := imported.Apply(revision, "office-qa", []xlsx.Operation{op})
		if err == nil || op.Type == "set_cell" && !errors.Is(err, xlsx.ErrDataValidation) {
			t.Fatalf("%s %s unexpectedly accepted for Calc output: %v", op.Type, op.Cell, err)
		}
		if imported.Snapshot().Revision != revision || !bytes.Equal(before, documentBytes(t, resaved)) {
			t.Fatalf("%s changed the rejected candidate", op.Type)
		}
	}
	applyWorkbook(t, imported, xlsx.Operation{Type: "set_cell", Sheet: "Rules", Cell: "A2", Value: "South"})
	applyWorkbook(t, imported, xlsx.Operation{Type: "paste_range", Sheet: "Rules", Range: "J2:L2",
		Cells: [][]xlsx.CellInput{{{Value: "C &copy;"}, {Value: 2}, {Value: 1.25}}}})
	applyWorkbook(t, imported, xlsx.Operation{Type: "set_cell", Sheet: "Rules", Cell: "J3", Value: "Ada's"})
	applyWorkbook(t, imported, xlsx.Operation{Type: "set_cell", Sheet: "Rules", Cell: "J4", Value: "Literal &apos;"})
	after := documentBytes(t, resaved)
	if !reflect.DeepEqual(beforeReportParts, pivotParts(t, after)) {
		t.Fatal("cell edit changed native Calc reports or caches")
	}
	marker := openWorkbook(t, resaved)
	checkCell(t, marker, "Rules", "A2", "South")
	checkCell(t, marker, "Rules", "J2", "C &copy;")
	checkCell(t, marker, "Rules", "J3", "Ada's")
	checkCell(t, marker, "Rules", "J4", "Literal &apos;")
	checkCell(t, marker, "Rules", "K2", "2")
	checkCell(t, marker, "Rules", "L2", "1.25")
	checkCell(t, marker, "Named", "D6", "69")
	checkCell(t, marker, "Fixed", "D5", "39")
	savedRules, err := marker.ReadRange("Rules", "A2:L4")
	if err != nil || !reflect.DeepEqual(rules.Validations, savedRules.Validations) ||
		!reflect.DeepEqual(rules.ConditionalRules, savedRules.ConditionalRules) {
		t.Fatalf("related and independent rules changed after the cell write: %v", err)
	}

	baseline := documentBytes(t, resaved)
	applyWorkbook(t, marker, xlsx.Operation{Type: "set_data_validation", Sheet: "Rules", Range: "K2:K4",
		Validation: &xlsx.ValidationRule{Type: "whole", Operator: "greaterThan", Minimum: &threshold}})
	changed := documentBytes(t, resaved)
	if bytes.Equal(baseline, changed) || !reflect.DeepEqual(beforeReportParts, pivotParts(t, changed)) {
		t.Fatal("rule dialog edit failed to isolate the target from the native pivots")
	}
	if _, err := marker.RestoreHistory(marker.Snapshot().Revision, "office-qa", "undo"); err != nil ||
		!bytes.Equal(baseline, documentBytes(t, resaved)) {
		t.Fatalf("rule undo did not restore exact bytes: %v", err)
	}

	// A new explicitly owned report can still be refreshed in the same book
	// without changing the reports and caches that Calc previously rewrote.
	applyWorkbook(t, marker, xlsx.Operation{Type: "add_sheet", Sheet: "Fresh"})
	applyWorkbook(t, marker, xlsx.Operation{Type: "create_pivot", Sheet: "Sheet1", Range: "A1:C4", Pivot: pivot("Fresh")})
	checkCell(t, marker, "Fresh", "D6", "69")
	applyWorkbook(t, marker, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "C2", Value: 13})
	applyWorkbook(t, marker, xlsx.Operation{Type: "refresh_pivot", Sheet: "Fresh"})
	checkCell(t, marker, "Fresh", "D6", "70")
	checkCell(t, marker, "Named", "D6", "69")
	checkCell(t, marker, "Fixed", "D5", "39")
	reportParts := pivotParts(t, documentBytes(t, resaved))
	for name, existing := range beforeReportParts {
		if !bytes.Equal(existing, reportParts[name]) {
			t.Fatalf("refresh of Fresh changed imported pivot part %s", name)
		}
	}
	refreshResaved := resaveWithLibreOffice(t, executable, resaved, "xlsx:Calc MS Excel 2007 XML")
	checkCell(t, openWorkbook(t, refreshResaved), "Fresh", "D6", "70")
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

func TestCalcResavedFixedSumRefreshesInPlace(t *testing.T) {
	executable := requireLibreOffice(t)
	source := filepath.Join(t.TempDir(), "Fixed sum.xlsx")
	workbook := excelize.NewFile()
	for _, sheet := range []string{"Summary", "Independent"} {
		if _, err := workbook.NewSheet(sheet); err != nil {
			t.Fatal(err)
		}
	}
	for i, values := range [][]any{{"Team", "Region", "Units"}, {"A", "East", 12}, {"B", "West", 27}, {"C", "East", 30}} {
		if err := workbook.SetSheetRow("Sheet1", "A"+strconv.Itoa(i+1), &values); err != nil {
			t.Fatal(err)
		}
	}
	if err := workbook.SaveAs(source); err != nil {
		t.Fatal(err)
	}
	if err := workbook.Close(); err != nil {
		t.Fatal(err)
	}
	author := openWorkbook(t, source)
	for _, input := range []struct{ sheet, bounds, aggregate string }{{"Summary", "A1:C4", "sum"}, {"Independent", "A1:C3", "count"}} {
		applyWorkbook(t, author, xlsx.Operation{Type: "create_pivot", Sheet: "Sheet1", Range: input.bounds,
			Pivot: &xlsx.PivotSpec{OutputSheet: input.sheet, Rows: 1, Columns: 2, Values: 3, Aggregate: input.aggregate}})
	}
	resaved := resaveWithLibreOffice(t, executable, source, "xlsx:Calc MS Excel 2007 XML")
	imported := openWorkbook(t, resaved)
	checkCell(t, imported, "Summary", "D6", "69")
	checkCell(t, imported, "Independent", "D5", "2")
	refresh := xlsx.Operation{Type: "refresh_pivot", Sheet: "Summary"}
	for _, fixture := range []struct{ name, from, to string }{
		{"alias", `Target="worksheets/sheet3.xml"`, `Target="worksheets/sheet2.xml"`},
		{"mode", `Target="worksheets/sheet2.xml"`, `Target="worksheets/sheet2.xml" TargetMode="Other"`},
	} {
		parts := xlsxZIPParts(t, documentBytes(t, resaved))
		const relationships = "xl/_rels/workbook.xml.rels"
		if bytes.Count(parts[relationships], []byte(fixture.from)) != 1 {
			t.Fatal("expected a unique worksheet relationship")
		}
		parts[relationships] = bytes.Replace(parts[relationships], []byte(fixture.from), []byte(fixture.to), 1)
		filename := filepath.Join(t.TempDir(), fixture.name+".xlsx")
		writeXLSXZIPParts(t, filename, parts)
		invalid := openWorkbook(t, filename)
		before, rev := documentBytes(t, filename), invalid.Snapshot().Revision
		if _, err := invalid.Apply(rev, "office-qa", []xlsx.Operation{refresh}); err == nil || !strings.Contains(err.Error(), "uniquely registered local worksheets") {
			t.Fatalf("refresh accepted malformed worksheet registration %s: %v", fixture.name, err)
		}
		if invalid.Snapshot().Revision != rev || !bytes.Equal(before, documentBytes(t, filename)) {
			t.Fatalf("refresh changed workbook with malformed worksheet registration %s", fixture.name)
		}
	}
	for _, scenario := range []struct {
		sheet, cell string
		value       any
	}{
		{"Sheet1", "A2", "changed group"},
		{"Sheet1", "C2", 30}, // A distinct cache item cannot merge with another value index.
		{"Summary", "D6", 999},
	} {
		applyWorkbook(t, imported, xlsx.Operation{Type: "set_cell", Sheet: scenario.sheet, Cell: scenario.cell, Value: scenario.value})
		before, revision := documentBytes(t, resaved), imported.Snapshot().Revision
		if _, err := imported.Apply(revision, "office-qa", []xlsx.Operation{refresh}); err == nil {
			t.Fatalf("allowed refresh after editing %s!%s", scenario.sheet, scenario.cell)
		}
		if imported.Snapshot().Revision != revision || !bytes.Equal(before, documentBytes(t, resaved)) {
			t.Fatal("refused refresh changed the workbook")
		}
		if _, err := imported.RestoreHistory(revision, "office-qa", "undo"); err != nil {
			t.Fatal(err)
		}
	}
	applyWorkbook(t, imported, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "C2", Value: 13})
	before, revision := documentBytes(t, resaved), imported.Snapshot().Revision
	applyWorkbook(t, imported, refresh)
	checkCell(t, imported, "Summary", "D6", "70")
	checkCell(t, imported, "Independent", "D5", "2")
	after := documentBytes(t, resaved)
	beforeParts, afterParts := xlsxZIPParts(t, before), xlsxZIPParts(t, after)
	var changed []string
	for part, original := range beforeParts {
		if !bytes.Equal(original, afterParts[part]) {
			changed = append(changed, part)
		}
	}
	reportPart := "xl/worksheets/sheet2.xml"
	var cachePart string
	for _, part := range changed {
		if strings.HasPrefix(part, "xl/pivotCache/pivotCacheDefinition") && bytes.Contains(beforeParts[part], []byte(`ref="A1:C4"`)) {
			cachePart = part
		}
	}
	if len(beforeParts) != len(afterParts) || len(changed) != 2 || !slices.Contains(changed, reportPart) || cachePart == "" {
		t.Fatalf("unrelated Calc parts changed: %v", changed)
	}
	expectedReport := beforeParts[reportPart]
	for _, cell := range []struct{ address, old, new string }{{"B3", "12", "13"}, {"D3", "12", "13"}, {"B6", "42", "43"}, {"D6", "69", "70"}} {
		value := regexp.MustCompile(`(<c r="` + cell.address + `"[^>]*><v>)` + cell.old + `(<\/v><\/c>)`)
		if len(value.FindAll(expectedReport, -1)) != 1 {
			t.Fatalf("missing original report cell %s", cell.address)
		}
		expectedReport = value.ReplaceAll(expectedReport, []byte(`${1}`+cell.new+`${2}`))
	}
	if !bytes.Equal(expectedReport, afterParts[reportPart]) {
		t.Fatal("refresh modified more than the four numeric worksheet payloads")
	}
	expectedCache := bytes.Replace(beforeParts[cachePart], []byte(`minValue="12"`), []byte(`minValue="13"`), 1)
	expectedCache = bytes.Replace(expectedCache, []byte(`<n v="12"/>`), []byte(`<n v="13"/>`), 1)
	if !bytes.Equal(expectedCache, afterParts[cachePart]) {
		t.Fatal("refresh modified more than one numeric cache item and its minimum")
	}
	if snapshot, err := imported.Apply(revision+1, "office-qa", []xlsx.Operation{refresh}); err != nil || snapshot.Revision != revision+1 || !bytes.Equal(after, documentBytes(t, resaved)) {
		t.Fatalf("unchanged native refresh created a revision: %+v %v", snapshot, err)
	}
	if _, err := imported.RestoreHistory(revision+1, "office-qa", "undo"); err != nil || !bytes.Equal(before, documentBytes(t, resaved)) {
		t.Fatalf("exact refresh undo failed: %v", err)
	}
	applyWorkbook(t, imported, refresh)
	native := resaveWithLibreOffice(t, executable, resaved, "xlsx:Calc MS Excel 2007 XML")
	reopened := openWorkbook(t, native)
	checkCell(t, reopened, "Summary", "D6", "70")
	checkCell(t, reopened, "Independent", "D5", "2")
}

func xlsxZIPParts(t *testing.T, content []byte) map[string][]byte {
	t.Helper()
	book, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	parts := make(map[string][]byte, len(book.File))
	for _, part := range book.File {
		reader, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		parts[part.Name], err = io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	return parts
}

func writeXLSXZIPParts(t *testing.T, filename string, parts map[string][]byte) {
	t.Helper()
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	for name, payload := range parts {
		part, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(payload); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, output.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}
