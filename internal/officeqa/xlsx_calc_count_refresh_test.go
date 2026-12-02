package officeqa

import (
	"bytes"
	"encoding/xml"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/xlsx"
	"github.com/xuri/excelize/v2"
)

func TestCalcRefreshesFixedTextCountInPlace(t *testing.T) {
	data := [][]any{
		{"Team", "Region", "Ticket", nil, "Group", "Market", "Units"},
		{"A", "East", "open", nil, "A", "East", 12},
		{"A", "West", nil, nil, "B", "West", 27},
		{"B", "East", "hold"},
		{"B", "West", "open"},
		{"C", "East", nil},
		{"C", "West", nil},
	}
	executable, native := calcFixedCountFixture(t, data)
	book := openWorkbook(t, native)
	checkCell(t, book, "Count", "D6", "3")
	refresh := xlsx.Operation{Type: "refresh_pivot", Sheet: "Count"}
	denied := func(op xlsx.Operation) {
		t.Helper()
		before, revision := documentBytes(t, native), book.Snapshot().Revision
		if _, err := book.Apply(revision, "office-qa", []xlsx.Operation{op}); err == nil {
			t.Fatalf("accepted unsupported native Count operation %s", op.Type)
		}
		if book.Snapshot().Revision != revision || !bytes.Equal(before, documentBytes(t, native)) {
			t.Fatal("rejected operation changed the file or revision")
		}
	}
	denied(xlsx.Operation{Type: "configure_pivot", Sheet: "Count", Pivot: &xlsx.PivotSpec{Rows: 2, Columns: 1, Values: 3, Aggregate: "count"}})
	applyWorkbook(t, book, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "C3", Value: "new\nline"})
	denied(refresh)
	applyWorkbook(t, book, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "C3", Value: "hold"})

	before, revision := documentBytes(t, native), book.Snapshot().Revision
	parts := xlsxZIPParts(t, before)
	verifyCountRecordAliasRefusal(t, before)
	applyWorkbook(t, book, refresh)
	checkCell(t, book, "Count", "C3", "1")
	checkCell(t, book, "Count", "D6", "4")
	checkCell(t, book, "Count", "D5", "")
	checkCell(t, book, "Other", "D5", "39")
	after := xlsxZIPParts(t, documentBytes(t, native))
	var records, worksheet string
	if len(parts) != len(after) {
		t.Fatal("Count refresh changed package inventory")
	}
	for name, data := range parts {
		if bytes.Equal(data, after[name]) {
			continue
		}
		if name == "xl/worksheets/sheet2.xml" {
			worksheet = name
		} else if strings.HasPrefix(name, "xl/pivotCache/pivotCacheRecords") && records == "" {
			records = name
		} else {
			t.Fatalf("Count refresh changed unrelated part %s", name)
		}
	}
	if records == "" || worksheet == "" {
		t.Fatal("Count refresh did not update both report cells and its cache records")
	}
	style := regexp.MustCompile(`<c r="C3" s="([0-9]+)"/>`).FindSubmatch(parts[worksheet])
	if len(style) == 0 || !bytes.Contains(after[worksheet], []byte(`<c r="C3" s="`+string(style[1])+`" t="n"><v>1</v></c>`)) {
		t.Fatal("Count refresh did not retain the existing style when filling a blank result")
	}
	if _, err := book.RestoreHistory(revision+1, "office-qa", "undo"); err != nil || !bytes.Equal(before, documentBytes(t, native)) {
		t.Fatalf("exact Count refresh undo failed: %v", err)
	}
	applyWorkbook(t, book, refresh)
	applyWorkbook(t, book, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "C4", Value: nil})
	applyWorkbook(t, book, refresh)
	checkCell(t, book, "Count", "B4", "")
	checkCell(t, book, "Count", "D6", "3")
	reopened := openWorkbook(t, resaveWithLibreOffice(t, executable, native, "xlsx:Calc MS Excel 2007 XML"))
	checkCell(t, reopened, "Count", "C3", "1")
	checkCell(t, reopened, "Count", "B4", "")
	checkCell(t, reopened, "Count", "D6", "3")
	checkCell(t, reopened, "Other", "D5", "39")
}

func calcFixedCountFixture(t *testing.T, data [][]any) (string, string) {
	t.Helper()
	executable := requireLibreOffice(t)
	source := filepath.Join(t.TempDir(), "Fixed count.xlsx")
	workbook := excelize.NewFile()
	for _, sheet := range []string{"Count", "Other"} {
		if _, err := workbook.NewSheet(sheet); err != nil {
			t.Fatal(err)
		}
	}

	for i, row := range data {
		if err := workbook.SetSheetRow("Sheet1", "A"+strconv.Itoa(i+1), &row); err != nil {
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
	for _, input := range []struct{ sheet, bounds, aggregate string }{{"Count", "A1:C7", "count"}, {"Other", "E1:G3", "sum"}} {
		applyWorkbook(t, author, xlsx.Operation{Type: "create_pivot", Sheet: "Sheet1", Range: input.bounds,
			Pivot: &xlsx.PivotSpec{OutputSheet: input.sheet, Rows: 1, Columns: 2, Values: 3, Aggregate: input.aggregate}})
	}
	native := resaveWithLibreOffice(t, executable, source, "xlsx:Calc MS Excel 2007 XML")
	return executable, native
}

func TestCalcRefreshesFixedNumericCountInPlace(t *testing.T) {
	executable, native := calcFixedCountFixture(t, [][]any{
		{"Team", "Region", "Ticket", nil, "Group", "Market", "Units"},
		{"A", "East", 0, nil, "A", "East", 12},
		{"A", "West", nil, nil, "B", "West", 27},
		{"B", "East", "0"},
		{"B", "West", 3.5},
		{"C", "East", nil},
		{"C", "West", nil},
	})
	book := openWorkbook(t, native)
	refresh := xlsx.Operation{Type: "refresh_pivot", Sheet: "Count"}
	set := func(cell string, value any) {
		t.Helper()
		applyWorkbook(t, book, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: cell, Value: value})
	}
	archive := func() map[string][]byte { return xlsxZIPParts(t, documentBytes(t, native)) }
	changed := func(before, after map[string][]byte, expectReport bool) {
		t.Helper()
		if len(before) != len(after) {
			t.Fatal("numeric Count refresh changed package inventory")
		}
		records, report := 0, false
		for name, original := range before {
			if bytes.Equal(original, after[name]) {
				continue
			}
			switch {
			case name == "xl/worksheets/sheet2.xml":
				report = true
			case strings.HasPrefix(name, "xl/pivotCache/pivotCacheRecords"):
				records++
			default:
				t.Fatalf("numeric Count refresh changed unrelated part %s", name)
			}
		}
		if records != 1 || report != expectReport {
			t.Fatalf("numeric Count touched unexpected parts: %d records, report changed %t", records, report)
		}
	}
	checkCell(t, book, "Count", "D6", "3")
	for _, unsupported := range []any{"new\nline", false} {
		set("C3", unsupported)
		before, revision := documentBytes(t, native), book.Snapshot().Revision
		if _, err := book.Apply(revision, "office-qa", []xlsx.Operation{refresh}); err == nil ||
			book.Snapshot().Revision != revision || !bytes.Equal(before, documentBytes(t, native)) {
			t.Fatalf("unsupported Count value %v was not rejected atomically: %v", unsupported, err)
		}
	}
	set("C3", 0)
	before := archive()
	applyWorkbook(t, book, refresh)
	after := archive()
	changed(before, after, true)
	checkCell(t, book, "Count", "D6", "4")
	checkCountCacheSlot(t, after, 1, "n", "0")

	set("C3", "0")
	before = archive()
	applyWorkbook(t, book, refresh)
	after = archive()
	changed(before, after, false)
	checkCell(t, book, "Count", "D6", "4")
	checkCountCacheSlot(t, after, 1, "s", "0")

	set("C6", 3.5)
	applyWorkbook(t, book, refresh)
	checkCell(t, book, "Count", "D6", "5")
	set("C2", nil)
	applyWorkbook(t, book, refresh)
	checkCell(t, book, "Count", "B3", "")
	checkCell(t, book, "Count", "B5", "1")
	checkCell(t, book, "Count", "D6", "4")
	reopened := openWorkbook(t, resaveWithLibreOffice(t, executable, native, "xlsx:Calc MS Excel 2007 XML"))
	checkCell(t, reopened, "Count", "B3", "")
	checkCell(t, reopened, "Count", "B5", "1")
	checkCell(t, reopened, "Count", "D6", "4")
	checkCell(t, reopened, "Other", "D5", "39")

	// A text value with the spelling of a new number must extend only the
	// string family of the mixed dictionary and retain numeric bounds.
	set("C3", "4.75")
	before = archive()
	applyWorkbook(t, book, refresh)
	after = archive()
	checkCountCacheSlot(t, after, 1, "s", "4.75")
	for name, data := range before {
		if strings.HasPrefix(name, "xl/pivotCache/pivotCacheDefinition") && bytes.Contains(data, []byte(`ref="A1:C7"`)) {
			want := bytes.Replace(data, []byte(`minValue="0" maxValue="3.5" count="4"><n v="0"/><n v="3.5"/><s v="0"/><m/>`),
				[]byte(`minValue="0" maxValue="3.5" count="5"><n v="0"/><n v="3.5"/><s v="0"/><m/><s v="4.75"/>`), 1)
			if bytes.Equal(data, want) || !bytes.Equal(after[name], want) {
				t.Fatal("text append changed the numeric bounds of the mixed cache")
			}
		}
	}
}

func TestCalcAppendsNewFixedCountText(t *testing.T) {
	executable, native := calcFixedCountFixture(t, [][]any{
		{"Team", "Region", "Ticket", nil, "Group", "Market", "Units"},
		{"A", "East", "open", nil, "A", "East", 12},
		{"A", "West", nil, nil, "B", "West", 27},
		{"B", "East", "hold"},
		{"B", "West", "open"},
		{"C", "East", nil},
		{"C", "West", nil},
	})
	book := openWorkbook(t, native)
	checkCell(t, book, "Count", "D6", "3")
	const ticket = `티켓 <신규> & "검토"`
	for _, cell := range []string{"C3", "C6"} {
		applyWorkbook(t, book, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: cell, Value: ticket})
	}
	prior, revision := documentBytes(t, native), book.Snapshot().Revision
	before := xlsxZIPParts(t, prior)
	refresh := xlsx.Operation{Type: "refresh_pivot", Sheet: "Count"}
	applyWorkbook(t, book, refresh)
	after := xlsxZIPParts(t, documentBytes(t, native))
	if len(before) != len(after) {
		t.Fatal("native Count changed package inventory")
	}
	var cacheName string
	for name, data := range before {
		if strings.HasPrefix(name, "xl/pivotCache/pivotCacheDefinition") && bytes.Contains(data, []byte(`ref="A1:C7"`)) {
			cacheName = name
			break
		}
	}
	if cacheName == "" {
		t.Fatal("missing imported Count cache")
	}
	records := strings.Replace(cacheName, "Definition", "Records", 1)
	for name, data := range before {
		wantChange := name == cacheName || name == records || name == "xl/worksheets/sheet2.xml"
		if bytes.Equal(data, after[name]) == wantChange {
			t.Fatalf("unexpected package change for %s (expected change %t)", name, wantChange)
		}
	}
	want := bytes.Replace(before[cacheName], []byte(` containsBlank="1" count="3"><s v="hold"/><s v="open"/><m/></sharedItems>`),
		[]byte(` containsBlank="1" count="4"><s v="hold"/><s v="open"/><m/><s v="티켓 &lt;신규&gt; &amp; &#34;검토&#34;"/></sharedItems>`), 1)
	if bytes.Equal(want, before[cacheName]) || !bytes.Equal(want, after[cacheName]) {
		t.Fatal("text cache growth did not preserve the existing entries and escape the single new entry")
	}
	checkCountCacheSlot(t, after, 0, "s", "open")
	checkCountCacheSlot(t, after, 1, "s", ticket)
	checkCountCacheSlot(t, after, 4, "s", ticket)
	checkCell(t, book, "Count", "D6", "5")
	checkCell(t, book, "Other", "D5", "39")
	if _, err := book.RestoreHistory(revision+1, "office-qa", "undo"); err != nil || !bytes.Equal(prior, documentBytes(t, native)) {
		t.Fatalf("exact imported text Count growth undo failed: %v", err)
	}
	applyWorkbook(t, book, refresh)
	calcResave := resaveWithLibreOffice(t, executable, native, "xlsx:Calc MS Excel 2007 XML")
	reopened := openWorkbook(t, calcResave)
	checkCell(t, reopened, "Count", "D6", "5")
	checkCell(t, reopened, "Other", "D5", "39")
	checkCell(t, reopened, "Sheet1", "C3", ticket)
	checkCountCacheSlot(t, xlsxZIPParts(t, documentBytes(t, calcResave)), 1, "s", ticket)
}

func TestCalcAppendsNewFixedCountNumbers(t *testing.T) {
	executable, native := calcFixedCountFixture(t, [][]any{
		{"Team", "Region", "Ticket", nil, "Group", "Market", "Units"},
		{"A", "East", 0, nil, "A", "East", 12},
		{"A", "West", nil, nil, "B", "West", 27},
		{"B", "East", "0"},
		{"B", "West", 3},
		{"C", "East", nil},
		{"C", "West", nil},
	})
	book := openWorkbook(t, native)
	refresh := xlsx.Operation{Type: "refresh_pivot", Sheet: "Count"}
	write := func(cell string, value float64) {
		t.Helper()
		applyWorkbook(t, book, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: cell, Value: value})
	}
	checkCell(t, book, "Count", "D6", "3")
	write("C3", 4.75)
	write("C6", 4.75)
	prior := documentBytes(t, native)
	before := xlsxZIPParts(t, prior)
	cacheName := ""
	for name, data := range before {
		if strings.HasPrefix(name, "xl/pivotCache/pivotCacheDefinition") && bytes.Contains(data, []byte(`ref="A1:C7"`)) {
			cacheName = name
		}
	}
	if cacheName == "" {
		t.Fatal("native Count cache is missing")
	}
	const rels = "xl/_rels/workbook.xml.rels"
	const worksheet = "xl/worksheets/sheet2.xml"
	records := strings.Replace(cacheName, "Definition", "Records", 1)
	otherParts := func(before, after map[string][]byte, changed ...string) {
		t.Helper()
		if len(before) != len(after) {
			t.Fatal("native Count changed package inventory")
		}
		for name, original := range before {
			wantChange := false
			for _, expected := range changed {
				wantChange = wantChange || name == expected
			}
			if bytes.Equal(original, after[name]) == wantChange {
				t.Fatalf("unexpected identity for package part %s: want change %t", name, wantChange)
			}
		}
	}
	denyGrowth := func(name, part string, replacement []byte, reason string) {
		t.Helper()
		parts := xlsxZIPParts(t, prior)
		parts[part] = replacement
		path := filepath.Join(t.TempDir(), name)
		writeXLSXZIPParts(t, path, parts)
		unsafe := openWorkbook(t, path)
		revision, original := unsafe.Snapshot().Revision, documentBytes(t, path)
		if _, err := unsafe.Apply(revision, "office-qa", []xlsx.Operation{refresh}); err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatalf("expected %s refusal, got %v", name, err)
		}
		if unsafe.Snapshot().Revision != revision || !bytes.Equal(original, documentBytes(t, path)) {
			t.Fatalf("unsupported cache %s changed file or revision", name)
		}
	}
	target := strings.Replace(strings.TrimPrefix(cacheName, "xl/"), "/pivotCacheDefinition", "/%70ivotCacheDefinition", 1)
	denyGrowth("aliased-cache.xlsx", rels, bytes.Replace(before[rels], []byte("</Relationships>"),
		[]byte(`<Relationship Id="rId99" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/customXml" Target="`+target+`"/></Relationships>`), 1),
		"exclusively linked local cache definition")
	denyGrowth("noncanonical-cache.xlsx", cacheName, bytes.Replace(before[cacheName], []byte(`maxValue="3"`), []byte(`maxValue="&#51;"`), 1),
		"dictionary cannot be extended")

	revision := book.Snapshot().Revision
	applyWorkbook(t, book, refresh)
	after := xlsxZIPParts(t, documentBytes(t, native))
	otherParts(before, after, cacheName, records, worksheet)
	checkCountCacheSlot(t, after, 1, "n", "4.75")
	checkCountCacheSlot(t, after, 4, "n", "4.75")
	want := bytes.Replace(before[cacheName], []byte(` containsInteger="1" minValue="0" maxValue="3" count="4"><n v="0"/><n v="3"/><s v="0"/><m/>`),
		[]byte(` minValue="0" maxValue="4.75" count="5"><n v="0"/><n v="3"/><s v="0"/><m/><n v="4.75"/>`), 1)
	if bytes.Equal(want, before[cacheName]) || !bytes.Equal(want, after[cacheName]) {
		t.Fatal("cache growth did not retain existing items or update native numeric metadata")
	}
	checkCell(t, book, "Count", "D6", "5")
	checkCell(t, book, "Other", "D5", "39")
	if _, err := book.RestoreHistory(revision+1, "office-qa", "undo"); err != nil || !bytes.Equal(prior, documentBytes(t, native)) {
		t.Fatalf("exact imported Count growth undo failed: %v", err)
	}
	applyWorkbook(t, book, refresh)
	write("C2", -2.5)
	before = xlsxZIPParts(t, documentBytes(t, native))
	applyWorkbook(t, book, refresh)
	after = xlsxZIPParts(t, documentBytes(t, native))
	otherParts(before, after, cacheName, records)
	checkCountCacheSlot(t, after, 0, "n", "-2.5")
	checkCountCacheSlot(t, after, 2, "s", "0")
	if !bytes.Contains(after[cacheName], []byte(`minValue="-2.5" maxValue="4.75" count="6"`)) {
		t.Fatal("minimum, maximum and dictionary count were not updated")
	}
	reopened := openWorkbook(t, resaveWithLibreOffice(t, executable, native, "xlsx:Calc MS Excel 2007 XML"))
	checkCell(t, reopened, "Count", "D6", "5")
	checkCell(t, reopened, "Other", "D5", "39")
	checkCell(t, reopened, "Sheet1", "C2", "-2.5")
}

func checkCountCacheSlot(t *testing.T, parts map[string][]byte, row int, kind, value string) {
	t.Helper()
	for name, data := range parts {
		if !strings.HasPrefix(name, "xl/pivotCache/pivotCacheDefinition") || !bytes.Contains(data, []byte(`ref="A1:C7"`)) {
			continue
		}
		var cache struct {
			Fields []struct {
				Shared struct {
					Items []struct {
						XMLName xml.Name
						Value   string `xml:"v,attr"`
					} `xml:",any"`
				} `xml:"sharedItems"`
			} `xml:"cacheFields>cacheField"`
		}
		var records struct {
			Rows []struct {
				Items []struct {
					Index int `xml:"v,attr"`
				} `xml:"x"`
			} `xml:"r"`
		}
		if err := xml.Unmarshal(data, &cache); err != nil {
			t.Fatal(err)
		}
		recordName := strings.Replace(name, "Definition", "Records", 1)
		if err := xml.Unmarshal(parts[recordName], &records); err != nil {
			t.Fatal(err)
		}
		cached := cache.Fields[2].Shared.Items[records.Rows[row].Items[2].Index]
		if cached.XMLName.Local != kind || cached.Value != value {
			t.Fatalf("row %d references %s=%q instead of %s=%q", row, cached.XMLName.Local, cached.Value, kind, value)
		}
		return
	}
	t.Fatal("imported Count cache not found")
}

func verifyCountRecordAliasRefusal(t *testing.T, content []byte) {
	t.Helper()
	parts := xlsxZIPParts(t, content)
	var target string
	for name, data := range parts {
		if strings.HasPrefix(name, "xl/pivotCache/pivotCacheDefinition") && bytes.Contains(data, []byte(`ref="A1:C7"`)) {
			target = strings.Replace(strings.TrimPrefix(name, "xl/"), "Definition", "Records", 1)
		}
	}
	if target == "" {
		t.Fatal("expected to find the native Count records")
	}
	const rels = "xl/_rels/workbook.xml.rels"
	parts[rels] = bytes.Replace(parts[rels], []byte("</Relationships>"),
		[]byte(`<Relationship Id="rId99" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/customXml" Target="`+target+`"/></Relationships>`), 1)
	aliased := filepath.Join(t.TempDir(), "aliased-count.xlsx")
	writeXLSXZIPParts(t, aliased, parts)
	book := openWorkbook(t, aliased)
	before, revision := documentBytes(t, aliased), book.Snapshot().Revision
	if _, err := book.Apply(revision, "office-qa", []xlsx.Operation{{Type: "refresh_pivot", Sheet: "Count"}}); err == nil || !strings.Contains(err.Error(), "exclusively linked local cache records") {
		t.Fatalf("expected aliased Count records refusal, got %v", err)
	}
	if book.Snapshot().Revision != revision || !bytes.Equal(before, documentBytes(t, aliased)) {
		t.Fatal("aliased Count refresh changed the workbook")
	}
}
