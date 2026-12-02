package xlsx

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestNativePivotCreatesValuesAndProtectsOtherParts(t *testing.T) {
	for _, aggregate := range []string{"sum", "count"} {
		t.Run(aggregate, func(t *testing.T) {
			book := excelize.NewFile()
			defer book.Close()
			if _, err := book.NewSheet("Summary"); err != nil {
				t.Fatal(err)
			}
			for row, values := range [][]any{
				{"Team", "Region", "Units", "Quarter"},
				{"A", "North", 12, "Q1"}, {"A", "South", 15, "Q2"},
				{"B", "North", 5, "Q1"}, {"B", "South", 17, "Q2"},
			} {
				address, _ := excelize.CoordinatesToCellName(1, row+1)
				if err := book.SetSheetRow("Sheet1", address, &values); err != nil {
					t.Fatal(err)
				}
			}
			file := filepath.Join(t.TempDir(), "Pivot exercise.xlsx")
			if err := book.SaveAs(file); err != nil {
				t.Fatal(err)
			}
			initial, _ := os.ReadFile(file)
			session, err := Open(file)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			pivot := &PivotSpec{OutputSheet: "Summary", Rows: 1, Columns: 2, Values: 3, Filter: 4, Aggregate: aggregate}
			operation := Operation{Type: "create_pivot", Sheet: "Sheet1", Range: "A1:D5", Pivot: pivot}
			snapshot, err := session.Apply(session.Snapshot().Revision, "human", []Operation{operation})
			if err != nil {
				t.Fatal(err)
			}
			native, _ := os.ReadFile(file)
			assertOtherPartsEqual(t, initial, native, "[Content_Types].xml", pivotWorkbookPath, pivotWorkbookRels,
				"xl/worksheets/sheet2.xml", "xl/worksheets/_rels/sheet2.xml.rels", pivotDefinitionPath, pivotDefinitionRels, pivotTablePath)
			parts, _, _, err := conditionalPackageParts(native, "Summary")
			if err != nil {
				t.Fatal(err)
			}
			definition, err := readWorksheetForValidation(parts[pivotTablePath])
			if err != nil || !strings.Contains(string(definition), `subtotal="`+aggregate+`"`) ||
				!strings.Contains(string(definition), "<pageFields") {
				t.Fatal("missing native aggregation/filter", string(definition), err)
			}
			grid, err := session.ReadRange("Summary", "A1:D7")
			expected := "49"
			if aggregate == "count" {
				expected = "4"
			}
			if err != nil || grid.Rows[0][0].Value != "Quarter" || grid.Rows[3][1].Value != "North" ||
				grid.Rows[6][3].Value != expected {
				t.Fatal("report was not populated", grid, err)
			}
			if _, err := session.Apply(snapshot.Revision, "ai", []Operation{operation}); err == nil {
				t.Fatal("existing pivot should be protected")
			}
			disk, _ := os.ReadFile(file)
			if !bytes.Equal(disk, native) || session.Snapshot().Revision != snapshot.Revision {
				t.Fatal("rejected request changed workbook")
			}
			if _, err := session.RestoreHistory(snapshot.Revision, "human", "undo"); err != nil {
				t.Fatal(err)
			}
			disk, _ = os.ReadFile(file)
			if !bytes.Equal(disk, initial) {
				t.Fatal("undo did not restore original")
			}
		})
	}
}

func TestNativePivotPreservesEmptyRowsWithCustomProperties(t *testing.T) {
	const source = `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="3" hidden="1" ht="40" customHeight="1"/></sheetData></worksheet>`
	if result, err := renderPivotReportSheet([]byte(source), [][]any{{"Label", float64(7)}}, true); err == nil || result != nil {
		t.Fatal("custom row metadata must be preserved by refusing this destination")
	}
}

func TestNativePivotClearsFormulasDependingOnTheReport(t *testing.T) {
	book := excelize.NewFile()
	defer book.Close()
	if _, err := book.NewSheet("Summary"); err != nil {
		t.Fatal(err)
	}
	if _, err := book.NewSheet("Witness"); err != nil {
		t.Fatal(err)
	}
	head, data := []any{"Team", "Region", "Units"}, []any{"A", "East", 12}
	file := filepath.Join(t.TempDir(), "Cached report.xlsx")
	for _, err := range []error{book.SetSheetRow("Sheet1", "A1", &head), book.SetSheetRow("Sheet1", "A2", &data),
		book.SetCellInt("Witness", "A1", 0), book.SetCellFormula("Witness", "A1", "SUM(Summary!B3)"), book.SaveAs(file)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	session, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if _, err := session.Apply(1, "human", []Operation{{Type: "create_pivot", Sheet: "Sheet1", Range: "A1:C2",
		Pivot: &PivotSpec{OutputSheet: "Summary", Rows: 1, Columns: 2, Values: 3, Aggregate: "sum"}}}); err != nil {
		t.Fatal(err)
	}
	witness, err := session.ReadRange("Witness", "A1")
	if err != nil {
		t.Fatal(err)
	}
	cell := witness.Rows[0][0]
	if cell.FormulaValueStatus != "unavailable" || cell.Value != "" || cell.Formula != "SUM(Summary!B3)" {
		t.Fatal("old report cache was not discarded", cell)
	}
	disk, _ := os.ReadFile(file)
	parts, _, _, err := conditionalPackageParts(disk, "Summary")
	if err != nil {
		t.Fatal(err)
	}
	workbook, err := readWorksheetForValidation(parts[pivotWorkbookPath])
	if err != nil || !strings.Contains(string(workbook), `fullCalcOnLoad="1"`) || !strings.Contains(string(workbook), "pivotCaches") {
		t.Fatal("recalculation flags or pivot cache relation not saved", err)
	}
}

func TestRefreshNativePivotAfterSourceChangeAndRejectEditedReport(t *testing.T) {
	book := excelize.NewFile()
	defer book.Close()
	if _, err := book.NewSheet("Summary"); err != nil {
		t.Fatal(err)
	}
	for row, values := range [][]any{
		{"Team", "Region", "Units", "Quarter"},
		{"A", "North", 12, "Q1"}, {"A", "South", 15, "Q2"},
		{"B", "North", 5, "Q1"}, {"B", "South", 17, "Q2"},
	} {
		address, _ := excelize.CoordinatesToCellName(1, row+1)
		if err := book.SetSheetRow("Sheet1", address, &values); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(t.TempDir(), "refreshed pivot.xlsx")
	if err := book.SaveAs(file); err != nil {
		t.Fatal(err)
	}
	session, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	apply := func(operation Operation) {
		t.Helper()
		if _, err := session.Apply(session.Snapshot().Revision, "human", []Operation{operation}); err != nil {
			t.Fatal(err)
		}
	}
	apply(Operation{Type: "create_pivot", Sheet: "Sheet1", Range: "A1:D5",
		Pivot: &PivotSpec{OutputSheet: "Summary", Rows: 1, Columns: 2, Values: 3, Filter: 4, Aggregate: "sum"}})
	apply(Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "A2", Value: "C"})
	apply(Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "C2", Value: 20})
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	apply(Operation{Type: "refresh_pivot", Sheet: "Summary"})
	after, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	assertOtherPartsEqual(t, before, after, "xl/worksheets/sheet2.xml", pivotTablePath)
	reopen, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer reopen.Close()
	grid, err := reopen.ReadRange("Summary", "A4:D8")
	if err != nil || grid.Rows[3][0].Value != "C" || grid.Rows[3][1].Value != "20" || grid.Rows[4][3].Value != "57" {
		t.Fatalf("unexpected refreshed report: %+v %v", grid, err)
	}
	parts, _, _, err := conditionalPackageParts(after, "Summary")
	if err != nil {
		t.Fatal(err)
	}
	pivot, err := readWorksheetForValidation(parts[pivotTablePath])
	if err != nil || !bytes.Contains(pivot, []byte(`ref="A3:D8"`)) {
		t.Fatalf("native report range was not updated: %v %s", err, pivot)
	}
	noChange := session.Snapshot().Revision
	apply(Operation{Type: "refresh_pivot", Sheet: "Summary"})
	if session.Snapshot().Revision != noChange {
		t.Fatal("no-op refresh made an undo step")
	}
	settings, err := session.ReadPivot("Summary")
	if err != nil || settings.SourceSheet != "Sheet1" || settings.SourceRange != "A1:D5" ||
		settings.Revision != noChange || settings.Pivot.Rows != 1 || settings.Pivot.Filter != 4 ||
		strings.Join(settings.Fields, ",") != "Team,Region,Units,Quarter" {
		t.Fatalf("the original field assignments are unavailable: %+v %v", settings, err)
	}
	configure := Operation{Type: "configure_pivot", Sheet: "Summary",
		Pivot: &PivotSpec{Rows: 2, Columns: 1, Values: 3, Aggregate: "count"}}
	if _, err := session.Apply(noChange-1, "ai", []Operation{configure}); err == nil {
		t.Fatal("a stale revision is not safe to reconfigure")
	}
	apply(configure)
	changed, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	assertOtherPartsEqual(t, after, changed, "xl/worksheets/sheet2.xml", pivotTablePath)
	settings, err = session.ReadPivot("Summary")
	if err != nil || settings.Pivot.Rows != 2 || settings.Pivot.Columns != 1 || settings.Pivot.Filter != 0 || settings.Pivot.Aggregate != "count" {
		t.Fatalf("new field assignments were not saved: %+v %v", settings, err)
	}
	grid, err = session.ReadRange("Summary", "A1:E5")
	if err != nil || grid.Rows[1][0].Value != "Region" || grid.Rows[4][4].Value != "4" {
		t.Fatalf("wrong reconfigured grid or grand total: %+v %v", grid, err)
	}
	noChange = session.Snapshot().Revision
	apply(configure)
	apply(Operation{Type: "refresh_pivot", Sheet: "Summary"})
	if session.Snapshot().Revision != noChange {
		t.Fatal("unchanged reconfiguration or refresh made an undo step")
	}
	apply(Operation{Type: "set_cell", Sheet: "Summary", Cell: "B5", Value: "manual"})
	modified, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	revision := session.Snapshot().Revision
	if _, err := session.Apply(revision, "ai", []Operation{{Type: "refresh_pivot", Sheet: "Summary"}}); err == nil {
		t.Fatal("refresh overwrote a manually edited report")
	}
	if _, err := session.Apply(revision, "ai", []Operation{configure}); err == nil {
		t.Fatal("configuration overwrote a manually edited report")
	}
	current, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(current, modified) || session.Snapshot().Revision != revision {
		t.Fatal("rejected refresh changed source bytes or revision", err)
	}
}

func TestRefreshNativePivotClearsReintroducedDependentCache(t *testing.T) {
	book := excelize.NewFile()
	defer book.Close()
	for _, name := range []string{"Summary", "Witness"} {
		if _, err := book.NewSheet(name); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(t.TempDir(), "Refresh with old cache.xlsx")
	header, row := []any{"Team", "Region", "Units"}, []any{"A", "East", 12}
	for _, err := range []error{book.SetSheetRow("Sheet1", "A1", &header), book.SetSheetRow("Sheet1", "A2", &row),
		book.SetCellFormula("Witness", "A1", "Summary!B3"), book.SaveAs(file)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	session, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	_, err = session.Apply(1, "human", []Operation{{Type: "create_pivot", Sheet: "Sheet1", Range: "A1:C2",
		Pivot: &PivotSpec{OutputSheet: "Summary", Rows: 1, Columns: 2, Values: 3, Aggregate: "sum"}}})
	session.Close()
	if err != nil {
		t.Fatal(err)
	}

	// Model a value-only producer writing newer source data without recalculating the pivot or its dependents.
	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	parts, sourcePath, _, err := conditionalPackageParts(content, "Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	_, witnessPath, _, err := conditionalPackageParts(content, "Witness")
	if err != nil {
		t.Fatal(err)
	}
	source, err := readWorksheetForValidation(parts[sourcePath])
	if err != nil || bytes.Count(source, []byte("<v>12</v>")) != 1 {
		t.Fatal("source fixture did not contain its original numeric value", err)
	}
	witness, err := readWorksheetForValidation(parts[witnessPath])
	if err != nil || bytes.Count(witness, []byte("</f></c>")) != 1 {
		t.Fatal("witness fixture did not contain its uncached formula", err)
	}
	content, err = replaceZIPParts(content, map[string][]byte{
		sourcePath:  bytes.Replace(source, []byte("<v>12</v>"), []byte("<v>30</v>"), 1),
		witnessPath: bytes.Replace(witness, []byte("</f></c>"), []byte("</f><v>12</v></c>"), 1),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, content, 0600); err != nil {
		t.Fatal(err)
	}
	session, err = Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	old, err := session.ReadRange("Witness", "A1")
	if err != nil || old.Rows[0][0].Value != "12" {
		t.Fatalf("stale cache fixture could not be read: %+v %v", old, err)
	}
	if _, err := session.Apply(1, "human", []Operation{{Type: "refresh_pivot", Sheet: "Summary"}}); err != nil {
		t.Fatal(err)
	}
	newReport, err := session.ReadRange("Summary", "B3")
	if err != nil || newReport.Rows[0][0].Value != "30" {
		t.Fatalf("refresh did not pick up changed source data: %+v %v", newReport, err)
	}
	current, err := session.ReadRange("Witness", "A1")
	if err != nil {
		t.Fatal(err)
	}
	cell := current.Rows[0][0]
	if cell.FormulaValueStatus != "unavailable" || cell.Value != "" || cell.Formula != "Summary!B3" {
		t.Fatal("refresh did not clear the stale dependent cache or changed the formula", cell)
	}
}

func TestNamedPivotFollowsTableResizeAndKeepsOtherReports(t *testing.T) {
	book := excelize.NewFile()
	defer book.Close()
	for _, output := range []string{"Summary", "Independent"} {
		if _, err := book.NewSheet(output); err != nil {
			t.Fatal(err)
		}
	}
	for index, row := range [][]any{
		{"Team", "Region", "Units"}, {"A", "East", 12}, {"B", "West", 27}, {"C", "East", 30},
	} {
		address, _ := excelize.CoordinatesToCellName(1, index+1)
		if err := book.SetSheetRow("Sheet1", address, &row); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(t.TempDir(), "Named and independent pivots.xlsx")
	if err := book.AddTable("Sheet1", &excelize.Table{Range: "A1:C3", Name: "Sales"}); err != nil {
		t.Fatal(err)
	}
	if err := book.SaveAs(file); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	parts, sheetPath, _, err := conditionalPackageParts(content, "Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	relsPath := partRelationshipsPath(sheetPath)
	rels, err := readWorksheetForValidation(parts[relsPath])
	if err != nil || bytes.Count(rels, []byte(`Target="../tables/table1.xml"`)) != 1 {
		t.Fatalf("unexpected native table relationship: %s %v", rels, err)
	}
	content, err = replaceZIPParts(content, map[string][]byte{
		relsPath: bytes.Replace(rels, []byte(`Target="../tables/table1.xml"`), []byte(`Target="/xl/tables/table1.xml"`), 1),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, content, 0600); err != nil {
		t.Fatal(err)
	}
	session, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	apply := func(op Operation) {
		t.Helper()
		if _, err := session.Apply(session.Snapshot().Revision, "human", []Operation{op}); err != nil {
			t.Fatal(err)
		}
	}
	readFile := func() []byte {
		t.Helper()
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	assertCell := func(sheet, ref, expected string) {
		t.Helper()
		rangeData, err := session.ReadRange(sheet, ref)
		if err != nil || rangeData.Rows[0][0].Value != expected {
			t.Fatalf("%s!%s: wanted %q, received %+v (%v)", sheet, ref, expected, rangeData, err)
		}
	}
	initial, err := session.ReadRange("Sheet1", "A1")
	if err != nil || len(initial.Tables) != 1 || initial.Tables[0].Name != "Sales" {
		t.Fatalf("native table source was not discoverable: %+v %v", initial, err)
	}
	apply(Operation{Type: "create_pivot", Sheet: "Sheet1", TableName: "Sales",
		Pivot: &PivotSpec{OutputSheet: "Summary", Rows: 1, Columns: 2, Values: 3, Aggregate: "sum"}})
	beforeSecond := readFile()
	apply(Operation{Type: "create_pivot", Sheet: "Sheet1", Range: "A1:C3",
		Pivot: &PivotSpec{OutputSheet: "Independent", Rows: 1, Columns: 2, Values: 3, Aggregate: "sum"}})
	afterSecond := readFile()
	assertOtherPartsEqual(t, beforeSecond, afterSecond, "xl/worksheets/sheet3.xml", "xl/worksheets/_rels/sheet3.xml.rels",
		"xl/pivotTables/pivotTable2.xml", "xl/pivotTables/_rels/pivotTable2.xml.rels", "xl/pivotCache/pivotCacheDefinition2.xml",
		pivotWorkbookPath, pivotWorkbookRels, "[Content_Types].xml")
	assertCell("Summary", "D5", "39")
	assertCell("Independent", "D5", "39")
	parts, _, _, err = conditionalPackageParts(afterSecond, "Summary")
	if err != nil {
		t.Fatal(err)
	}
	cache, err := readPackageXML[nativePivotSource](parts, pivotDefinitionPath)
	if err != nil || cache.Cache.Worksheet.Name != "Sales" || cache.Cache.Worksheet.Range != "" {
		t.Fatalf("the pivot did not retain a structured source: %+v %v", cache, err)
	}
	apply(Operation{Type: "resize_table", Sheet: "Sheet1", TableName: "Sales", Range: "A1:C4"})
	settings, err := session.ReadPivot("Summary")
	if err != nil || settings.SourceTable != "Sales" || settings.SourceRange != "A1:C4" {
		t.Fatalf("the named pivot did not resolve the resized bounds: %+v %v", settings, err)
	}
	beforeRefresh := readFile()
	apply(Operation{Type: "refresh_pivot", Sheet: "Summary"})
	assertOtherPartsEqual(t, beforeRefresh, readFile(), "xl/worksheets/sheet2.xml", pivotTablePath)
	assertCell("Summary", "D6", "69")
	assertCell("Independent", "D5", "39")
	beforeConfigure := readFile()
	apply(Operation{Type: "configure_pivot", Sheet: "Independent",
		Pivot: &PivotSpec{Rows: 2, Columns: 1, Values: 3, Aggregate: "count"}})
	assertOtherPartsEqual(t, beforeConfigure, readFile(), "xl/worksheets/sheet3.xml", "xl/pivotTables/pivotTable2.xml")
	assertCell("Independent", "D5", "2")
	assertCell("Summary", "D6", "69")

	// A second pivot can point to the same native workbook cache ID even
	// without having a relationship to the same cache part.
	saved := readFile()
	parts, _, _, err = conditionalPackageParts(saved, "Independent")
	if err != nil {
		t.Fatal(err)
	}
	second := "xl/pivotTables/pivotTable2.xml"
	definition, err := readWorksheetForValidation(parts[second])
	if err != nil || bytes.Count(definition, []byte(`cacheId="3"`)) != 1 {
		t.Fatalf("unexpected second native cache ID: %s %v", definition, err)
	}
	shared, err := replaceZIPParts(saved, map[string][]byte{second: bytes.Replace(definition, []byte(`cacheId="3"`), []byte(`cacheId="2"`), 1)})
	if err != nil {
		t.Fatal(err)
	}
	sharedFile := filepath.Join(t.TempDir(), "Ambiguous pivot.xlsx")
	if err := os.WriteFile(sharedFile, shared, 0600); err != nil {
		t.Fatal(err)
	}
	imported, err := Open(sharedFile)
	if err != nil {
		t.Fatal(err)
	}
	defer imported.Close()
	if _, err := imported.Apply(1, "human", []Operation{{Type: "refresh_pivot", Sheet: "Summary"}}); err == nil || !strings.Contains(err.Error(), "shared by another report") {
		t.Fatalf("a shared cache ID was accepted: %v", err)
	}
	if data, err := os.ReadFile(sharedFile); err != nil || !bytes.Equal(shared, data) || imported.Snapshot().Revision != 1 {
		t.Fatal("the rejected refresh changed workbook contents or revision", err)
	}
}
