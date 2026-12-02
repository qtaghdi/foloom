package officeqa

import (
	"bytes"
	"encoding/xml"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/xlsx"
	"github.com/xuri/excelize/v2"
)

func TestCalcRefreshesExistingPageFieldPivots(t *testing.T) {
	executable := requireLibreOffice(t)
	fixture := filepath.Join(t.TempDir(), "Filtered Native.xlsx")
	file := excelize.NewFile()
	for _, sheet := range []string{"Summary", "Counts", "Independent"} {
		if _, err := file.NewSheet(sheet); err != nil {
			t.Fatal(err)
		}
	}
	for i, row := range [][]any{
		{"Memo", "Amount", "Region", "Dept", "Team", "SKU", nil, "Team", "Market", "Units"},
		{"first", 10, "East", "Active", "A", 3, nil, "Q", "North", 3},
		{"second", 12, "West", "Active", "B", 5, nil, "R", "South", 22},
		{"third", 21, "West", "Paused", "Z", 2},
		{"fourth", 4, "North", "Archived", "B", 3},
		{"fifth", 13, "East", "Paused", "A", 9},
		nil,
		{"Memo", "Amount", "Region", "Dept", "Team", "SKU"},
		{"first", 10, "East", "Active", "A", "ready"},
		{"second", 12, "West", "Paused", "B", nil},
	} {
		if row == nil {
			continue
		}
		if err := file.SetSheetRow("Sheet1", "B"+strconv.Itoa(i+2), &row); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.SaveAs(fixture); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	book := openWorkbook(t, fixture)
	for _, op := range []xlsx.Operation{
		{Type: "create_pivot", Sheet: "Sheet1", Range: "B2:G7", Pivot: &xlsx.PivotSpec{OutputSheet: "Summary", Rows: 5, Columns: 3, Values: 2, Filter: 4, Aggregate: "sum"}},
		{Type: "create_pivot", Sheet: "Sheet1", Range: "B9:G11", Pivot: &xlsx.PivotSpec{OutputSheet: "Counts", Rows: 5, Columns: 3, Values: 6, Filter: 4, Aggregate: "count"}},
		{Type: "create_pivot", Sheet: "Sheet1", Range: "I2:K4", Pivot: &xlsx.PivotSpec{OutputSheet: "Independent", Rows: 1, Columns: 2, Values: 3, Aggregate: "sum"}},
	} {
		applyWorkbook(t, book, op)
	}
	const filter = "xlsx:Calc MS Excel 2007 XML"
	native := resaveWithLibreOffice(t, executable, fixture, filter)
	t.Run("selected page", func(t *testing.T) {
		verifyCalcSelectedPagePivot(t, executable, native, filter)
	})
	t.Run("selected pages", func(t *testing.T) {
		verifyCalcMultiplePagesPivot(t, executable, native, filter)
	})
	book = openWorkbook(t, native)
	checkCell(t, book, "Summary", "E8", "60")
	checkCell(t, book, "Counts", "D7", "1")
	checkCell(t, book, "Summary", "A1", "Dept")
	checkCell(t, book, "Summary", "B1", "- all -")
	checkCell(t, book, "Counts", "B1", "- all -")
	verifyRejected := func(targetSheet, address string, value any) {
		t.Helper()
		applyWorkbook(t, book, xlsx.Operation{Type: "set_cell", Sheet: targetSheet, Cell: address, Value: value})
		before, rev := documentBytes(t, native), book.Snapshot().Revision
		if _, err := book.Apply(rev, "office-qa", []xlsx.Operation{{Type: "refresh_pivot", Sheet: "Summary"}}); err == nil ||
			book.Snapshot().Revision != rev || !bytes.Equal(before, documentBytes(t, native)) {
			t.Fatalf("invalid page state changed the workbook at %s!%s: %v", targetSheet, address, err)
		}
		if _, err := book.RestoreHistory(rev, "office-qa", "undo"); err != nil {
			t.Fatal(err)
		}
	}
	verifyRejected("Sheet1", "E3", "Paused")
	verifyRejected("Summary", "B1", "Active")
	for _, test := range []struct {
		sheet, sourceCell, rangeRef, reportPart, reportCell, newTotal string
		value                                                         any
	}{
		{"Summary", "C3", "B2:G7", "xl/worksheets/sheet2.xml", "E8", "62.5", 12.5},
		{"Counts", "G11", "B9:G11", "xl/worksheets/sheet3.xml", "D7", "2", "queued"},
	} {
		applyWorkbook(t, book, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: test.sourceCell, Value: test.value})
		prior, rev := documentBytes(t, native), book.Snapshot().Revision
		refresh := xlsx.Operation{Type: "refresh_pivot", Sheet: test.sheet}
		applyWorkbook(t, book, refresh)
		after := documentBytes(t, native)
		a, b := xlsxZIPParts(t, prior), xlsxZIPParts(t, after)
		var cache string
		for name, data := range a {
			if strings.Contains(name, "/pivotCacheDefinition") && bytes.Contains(data, []byte(`ref="`+test.rangeRef+`"`)) {
				cache = name
			}
		}
		want := []string{test.reportPart, cache}
		if test.sheet == "Counts" {
			want = append(want, strings.Replace(cache, "Definition", "Records", 1))
		}
		if cache == "" || len(a) != len(b) {
			t.Fatal("missing preserved Calc package inventory")
		}
		for name, data := range a {
			if bytes.Equal(data, b[name]) == slices.Contains(want, name) {
				t.Fatalf("unexpected change after %s refresh: %s", test.sheet, name)
			}
		}
		checkCell(t, book, test.sheet, "B1", "- all -")
		checkCell(t, book, test.sheet, test.reportCell, test.newTotal)
		if _, err := book.RestoreHistory(rev+1, "office-qa", "undo"); err != nil || !bytes.Equal(documentBytes(t, native), prior) {
			t.Fatalf("undo did not restore bytes: %v", err)
		}
		if _, err := book.RestoreHistory(rev+2, "office-qa", "redo"); err != nil || !bytes.Equal(documentBytes(t, native), after) {
			t.Fatalf("redo did not restore bytes: %v", err)
		}
	}
	checked := openWorkbook(t, resaveWithLibreOffice(t, executable, native, filter))
	checkCell(t, checked, "Summary", "E8", "62.5")
	checkCell(t, checked, "Counts", "D7", "2")
	checkCell(t, checked, "Independent", "D5", "25")
	checkCell(t, checked, "Summary", "B1", "- all -")
	checkCell(t, checked, "Counts", "B1", "- all -")
}

func summaryFixturePivotDefinition(t *testing.T, parts map[string][]byte) string {
	t.Helper()
	// Calc assigns part numbers independently of worksheet order. Summary
	// was created first under this report name and Counts is FoloomPivot_2.
	definition := ""
	for part, data := range parts {
		if !strings.HasPrefix(part, "xl/pivotTables/pivotTable") || !strings.HasSuffix(part, ".xml") {
			continue
		}
		var report struct {
			Name string `xml:"name,attr"`
		}
		if err := xml.Unmarshal(data, &report); err != nil {
			t.Fatal(err)
		}
		if report.Name == "FoloomPivot" {
			if definition != "" {
				t.Fatal("ambiguous Summary pivot definition")
			}
			definition = part
		}
	}
	if definition == "" {
		t.Fatal("missing Summary pivot definition")
	}
	return definition
}

func verifyCalcSelectedPagePivot(t *testing.T, executable, native, filter string) {
	t.Helper()
	parts := xlsxZIPParts(t, documentBytes(t, native))
	definition := summaryFixturePivotDefinition(t, parts)
	all := []byte(`<pageField fld="3" hier="-1"/>`)
	if bytes.Count(parts[definition], all) != 1 {
		t.Fatal("expected the single page field")
	}
	// Seed a single selection with the native OOXML item index. Calc computes
	// the selected page and rewrites it to its hidden-member representation.
	parts[definition] = bytes.Replace(parts[definition], all, []byte(`<pageField fld="3" item="0" hier="-1"/>`), 1)
	seed := filepath.Join(t.TempDir(), "Selected native page.xlsx")
	writeXLSXZIPParts(t, seed, parts)
	selected := resaveWithLibreOffice(t, executable, seed, filter)
	book := openWorkbook(t, selected)
	checkCell(t, book, "Summary", "B1", "Active")
	checkCell(t, book, "Summary", "D7", "22")
	checkCell(t, book, "Summary", "E8", "")
	checkCell(t, book, "Independent", "D5", "25")
	refresh := xlsx.Operation{Type: "refresh_pivot", Sheet: "Summary"}
	for _, edit := range []struct {
		cell  string
		value float64
	}{{"C3", 14.5}, {"C5", 29}} {
		applyWorkbook(t, book, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: edit.cell, Value: edit.value})
		before := xlsxZIPParts(t, documentBytes(t, selected))
		applyWorkbook(t, book, refresh)
		after := xlsxZIPParts(t, documentBytes(t, selected))
		const report = "xl/worksheets/sheet2.xml"
		for name, previous := range before {
			cache := strings.Contains(name, "/pivotCacheDefinition") && bytes.Contains(previous, []byte(`ref="B2:G7"`))
			reportChange := name == report && edit.cell == "C3"
			if bytes.Equal(previous, after[name]) == (cache || reportChange) {
				t.Fatalf("unexpected part change for %s: %s", edit.cell, name)
			}
		}
		checkCell(t, book, "Summary", "B1", "Active")
		checkCell(t, book, "Summary", "D7", "26.5")
	}
	reopened := openWorkbook(t, resaveWithLibreOffice(t, executable, selected, filter))
	checkCell(t, reopened, "Summary", "B1", "Active")
	checkCell(t, reopened, "Summary", "D7", "26.5")
	checkCell(t, reopened, "Independent", "D5", "25")
}

func verifyCalcMultiplePagesPivot(t *testing.T, executable, native, filter string) {
	t.Helper()
	parts := xlsxZIPParts(t, documentBytes(t, native))
	definition := summaryFixturePivotDefinition(t, parts)
	archived := -1
	for part, data := range parts {
		if !strings.Contains(part, "/pivotCacheDefinition") || !bytes.Contains(data, []byte(`ref="B2:G7"`)) {
			continue
		}
		var cache struct {
			Fields []struct {
				Name   string `xml:"name,attr"`
				Labels []struct {
					Value string `xml:"v,attr"`
				} `xml:"sharedItems>s"`
			} `xml:"cacheFields>cacheField"`
		}
		if err := xml.Unmarshal(data, &cache); err != nil {
			t.Fatal(err)
		}
		for _, field := range cache.Fields {
			if field.Name != "Dept" {
				continue
			}
			for index, label := range field.Labels {
				if label.Value == "Archived" {
					archived = index
				}
			}
		}
	}
	if archived < 0 {
		t.Fatal("missing the Archived fixture cache member")
	}
	page := regexp.MustCompile(`<pivotField\b[^>]*axis="axisPage"[^>]*>.*?</pivotField>`)
	field := page.Find(parts[definition])
	member := []byte(`<item x="` + strconv.Itoa(archived) + `"/>`)
	if bytes.Count(field, member) != 1 {
		t.Fatal("expected one visible Archived fixture member")
	}
	// Select Active and Paused. Calc saves the set as hidden flags and updates
	// the displayed caption and axis ranges itself when reading the seed.
	update := bytes.Replace(field, []byte("<pivotField "), []byte(`<pivotField multipleItemSelectionAllowed="1" `), 1)
	update = bytes.Replace(update, member, []byte(`<item h="1" x="`+strconv.Itoa(archived)+`"/>`), 1)
	parts[definition] = bytes.Replace(parts[definition], field, update, 1)
	seed := filepath.Join(t.TempDir(), "Two selected pages.xlsx")
	writeXLSXZIPParts(t, seed, parts)
	selected := resaveWithLibreOffice(t, executable, seed, filter)
	book := openWorkbook(t, selected)
	checkCell(t, book, "Summary", "B1", "- multiple -")
	checkCell(t, book, "Summary", "D8", "56")
	checkCell(t, book, "Summary", "E8", "")
	refresh := xlsx.Operation{Type: "refresh_pivot", Sheet: "Summary"}
	save := func(sheet, cell string, value any) {
		t.Helper()
		applyWorkbook(t, book, xlsx.Operation{Type: "set_cell", Sheet: sheet, Cell: cell, Value: value})
	}
	for _, invalid := range []struct{ sheet, cell, value string }{
		{"Summary", "B1", "- all -"}, {"Sheet1", "E6", "Active"},
	} {
		save(invalid.sheet, invalid.cell, invalid.value)
		before, revision := documentBytes(t, selected), book.Snapshot().Revision
		if _, err := book.Apply(revision, "office-qa", []xlsx.Operation{refresh}); err == nil ||
			book.Snapshot().Revision != revision || !bytes.Equal(before, documentBytes(t, selected)) {
			t.Fatal("changed page membership or caption must retain the original file and revision")
		}
		if _, err := book.RestoreHistory(revision, "office-qa", "undo"); err != nil {
			t.Fatal(err)
		}
	}
	for _, edit := range []struct {
		cell, total string
		value       float64
		included    bool
	}{{"C3", "60.5", 14.5, true}, {"C5", "62.5", 23, true}, {"C6", "62.5", 9, false}} {
		save("Sheet1", edit.cell, edit.value)
		before, revision := documentBytes(t, selected), book.Snapshot().Revision
		applyWorkbook(t, book, refresh)
		after := documentBytes(t, selected)
		oldParts, newParts := xlsxZIPParts(t, before), xlsxZIPParts(t, after)
		if len(oldParts) != len(newParts) {
			t.Fatal("refresh changed the package inventory")
		}
		for part, data := range oldParts {
			cache := strings.Contains(part, "/pivotCacheDefinition") && bytes.Contains(data, []byte(`ref="B2:G7"`))
			report := part == "xl/worksheets/sheet2.xml" && edit.included
			if bytes.Equal(data, newParts[part]) == (cache || report) {
				t.Fatalf("unexpected part change for %s: %s", edit.cell, part)
			}
		}
		checkCell(t, book, "Summary", "B1", "- multiple -")
		checkCell(t, book, "Summary", "D8", edit.total)
		if _, err := book.RestoreHistory(revision+1, "office-qa", "undo"); err != nil || !bytes.Equal(before, documentBytes(t, selected)) {
			t.Fatalf("could not restore the exact file before refresh: %v", err)
		}
		if _, err := book.RestoreHistory(revision+2, "office-qa", "redo"); err != nil || !bytes.Equal(after, documentBytes(t, selected)) {
			t.Fatalf("could not restore the exact file after refresh: %v", err)
		}
	}
	reopened := openWorkbook(t, resaveWithLibreOffice(t, executable, selected, filter))
	checkCell(t, reopened, "Summary", "B1", "- multiple -")
	checkCell(t, reopened, "Summary", "D8", "62.5")
	checkCell(t, reopened, "Summary", "E8", "")
	checkCell(t, reopened, "Counts", "D7", "1")
	checkCell(t, reopened, "Independent", "D5", "25")
}
