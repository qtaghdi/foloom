package officeqa

import (
	"bytes"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/xlsx"
	"github.com/xuri/excelize/v2"
)

func TestCalcRemapsFixedSumCacheIndexes(t *testing.T) {
	executable := requireLibreOffice(t)
	source := filepath.Join(t.TempDir(), "Repeated fixed sum.xlsx")
	file := excelize.NewFile()
	for _, sheet := range []string{"Summary", "Independent"} {
		if _, err := file.NewSheet(sheet); err != nil {
			t.Fatal(err)
		}
	}
	for i, row := range [][]any{
		{"Team", "Region", "Units", nil, "Group", "Market", "Status"},
		{"A", "East", 12, nil, "K", "East", "one"},
		{"B", "West", 12, nil, "L", "West", "two"},
		{"C", "East", 27},
	} {
		if err := file.SetSheetRow("Sheet1", "A"+strconv.Itoa(i+1), &row); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.SaveAs(source); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	author := openWorkbook(t, source)
	for _, report := range []struct{ sheet, bounds, aggregate string }{{"Summary", "A1:C4", "sum"}, {"Independent", "E1:G3", "count"}} {
		applyWorkbook(t, author, xlsx.Operation{Type: "create_pivot", Sheet: "Sheet1", Range: report.bounds,
			Pivot: &xlsx.PivotSpec{OutputSheet: report.sheet, Rows: 1, Columns: 2, Values: 3, Aggregate: report.aggregate}})
	}

	const filter = "xlsx:Calc MS Excel 2007 XML"
	native := resaveWithLibreOffice(t, executable, source, filter)
	book := openWorkbook(t, native)
	checkCell(t, book, "Summary", "D6", "51")
	checkCell(t, book, "Independent", "D5", "2")
	refresh := xlsx.Operation{Type: "refresh_pivot", Sheet: "Summary"}
	write := func(cell string, value float64) {
		t.Helper()
		applyWorkbook(t, book, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: cell, Value: value})
	}
	readBytes := func() []byte { return documentBytes(t, native) }
	parts := func() map[string][]byte { return xlsxZIPParts(t, readBytes()) }

	var definition string
	for name, content := range parts() {
		if strings.HasPrefix(name, "xl/pivotCache/pivotCacheDefinition") && bytes.Contains(content, []byte(`ref="A1:C4"`)) {
			definition = name
		}
	}
	if definition == "" {
		t.Fatal("missing Calc SUM definition")
	}
	records := strings.Replace(definition, "Definition", "Records", 1)
	const report = "xl/worksheets/sheet2.xml"
	lastIndex := regexp.MustCompile(`<r><x v="[0-9]+"/><x v="[0-9]+"/><x v="([0-9]+)"/></r>`)
	indexes := func(archive map[string][]byte) []string {
		var out []string
		for _, match := range lastIndex.FindAllSubmatch(archive[records], -1) {
			out = append(out, string(match[1]))
		}
		return out
	}
	assertParts := func(before, after map[string][]byte, changed ...string) {
		t.Helper()
		if len(before) != len(after) {
			t.Fatal("SUM refresh changed package inventory")
		}
		for name, data := range before {
			if bytes.Equal(data, after[name]) == slices.Contains(changed, name) {
				t.Fatalf("unexpected SUM part difference on %s", name)
			}
		}
	}
	denyAliasedPart := func(targetPart, reason string) {
		t.Helper()
		archive := parts()
		rels := "xl/_rels/workbook.xml.rels"
		target := strings.Replace(strings.TrimPrefix(targetPart, "xl/"), "/pivotCache", "/%70ivotCache", 1)
		archive[rels] = bytes.Replace(archive[rels], []byte("</Relationships>"),
			[]byte(`<Relationship Id="rId99" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/customXml" Target="`+target+`"/></Relationships>`), 1)
		aliased := filepath.Join(t.TempDir(), "Aliased Sum.xlsx")
		writeXLSXZIPParts(t, aliased, archive)
		s := openWorkbook(t, aliased)
		before, rev := documentBytes(t, aliased), s.Snapshot().Revision
		if _, err := s.Apply(rev, "office-qa", []xlsx.Operation{refresh}); err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatalf("SUM refresh didn't reject aliased part %s: %v", targetPart, err)
		}
		if s.Snapshot().Revision != rev || !bytes.Equal(before, documentBytes(t, aliased)) {
			t.Fatal("rejected SUM refresh changed the workbook")
		}
	}

	write("C2", 13.5)
	initial, initialParts := readBytes(), parts()
	applyWorkbook(t, book, refresh)
	split := parts()
	assertParts(initialParts, split, definition, records, report)
	if !slices.Equal(indexes(initialParts), []string{"0", "0", "1"}) || !slices.Equal(indexes(split), []string{"2", "0", "1"}) {
		t.Fatalf("SUM split didn't keep unchanged rows indexed: %v → %v", indexes(initialParts), indexes(split))
	}
	if !bytes.Contains(split[definition], []byte(`count="3"><n v="12"/><n v="27"/><n v="13.5"/>`)) {
		t.Fatal("SUM split didn't extend the value-only dictionary")
	}
	checkCell(t, book, "Summary", "D6", "52.5")
	if _, err := book.RestoreHistory(book.Snapshot().Revision, "office-qa", "undo"); err != nil || !bytes.Equal(readBytes(), initial) {
		t.Fatalf("SUM undo didn't restore exact bytes: %v", err)
	}
	denyAliasedPart(records, "exclusively linked local cache records")
	denyAliasedPart(definition, "exclusively linked local cache definition")
	applyWorkbook(t, book, refresh)

	write("C3", 13.5)
	before := parts()
	applyWorkbook(t, book, refresh)
	merged := parts()
	assertParts(before, merged, records, report)
	if !slices.Equal(indexes(merged), []string{"2", "2", "1"}) {
		t.Fatalf("converged SUM values don't share one index: %v", indexes(merged))
	}
	checkCell(t, book, "Summary", "D6", "54")

	write("C4", -4.25)
	before = parts()
	applyWorkbook(t, book, refresh)
	reused := parts()
	assertParts(before, reused, definition, records, report)
	if !slices.Equal(indexes(reused), []string{"2", "2", "0"}) || !bytes.Contains(reused[definition], []byte(`minValue="-4.25" maxValue="27" count="3"><n v="-4.25"/><n v="27"/><n v="13.5"/>`)) {
		t.Fatal("SUM didn't reuse the first idle index or update the bounds")
	}
	checkCell(t, book, "Summary", "D6", "22.75")
	checkCell(t, book, "Independent", "D5", "2")
	saved, revision := readBytes(), book.Snapshot().Revision
	if snapshot, err := book.Apply(revision, "office-qa", []xlsx.Operation{refresh}); err != nil ||
		snapshot.Revision != revision || !bytes.Equal(saved, readBytes()) {
		t.Fatalf("identical refresh diverged: revision %d, %v", snapshot.Revision, err)
	}

	reopened := openWorkbook(t, resaveWithLibreOffice(t, executable, native, filter))
	checkCell(t, reopened, "Summary", "D6", "22.75")
	checkCell(t, reopened, "Summary", "B3", "13.5")
	checkCell(t, reopened, "Summary", "C4", "13.5")
	checkCell(t, reopened, "Summary", "B5", "-4.25")
	checkCell(t, reopened, "Independent", "D5", "2")
	applyWorkbook(t, reopened, xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "C2", Value: 15.75})
	applyWorkbook(t, reopened, refresh)
	checkCell(t, reopened, "Summary", "B3", "15.75")
	checkCell(t, reopened, "Summary", "D6", "25")
	checkCell(t, reopened, "Independent", "D5", "2")
}
