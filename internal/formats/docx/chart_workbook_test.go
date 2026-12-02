package docx

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

const seriesChartPath = "word/charts/chart1.xml"
const seriesWorkbookPath = "word/embeddings/source.xlsx"

func makeChartSeriesFixture(t *testing.T, kind string) (string, []byte) {
	t.Helper()
	workbook := excelize.NewFile()
	defer workbook.Close()
	if err := workbook.SetSheetName("Sheet1", "Q1 Data"); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		address string
		value   any
	}{
		{"A2", "January"}, {"A3", "February"}, {"B1", "North"}, {"C1", "South"}, {"B2", 7}, {"B3", 3.5}, {"C2", 12}, {"C3", 14},
	} {
		if err := workbook.SetCellValue("Q1 Data", item.address, item.value); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := workbook.NewSheet("Keep"); err != nil {
		t.Fatal(err)
	}
	if err := workbook.SetCellStr("Keep", "A1", "Preserve this entire part"); err != nil {
		t.Fatal(err)
	}
	style, err := workbook.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		t.Fatal(err)
	}
	if err := workbook.SetCellStyle("Q1 Data", "C3", "C3", style); err != nil {
		t.Fatal(err)
	}
	buffer, err := workbook.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	chart := nativeChartXML(ChartInsert{Title: "Q1 totals", Kind: kind, Points: []ChartInputPoint{{Label: "January", Value: "7"}, {Label: "February", Value: "3.5"}}})
	start := strings.Index(chart, "<c:ser>")
	end := strings.Index(chart, "</c:ser>") + len("</c:ser>")
	if start < 0 || end <= start {
		t.Fatal("native chart fixture lacks a series")
	}
	chart = chart[:start] + chartFixtureSeries(0, "North", "B", "7", "3.5") + chartFixtureSeries(1, "South", "C", "12", "14") + chart[end:]
	chart = strings.Replace(chart, `<c:chartSpace`, `<c:chartSpace xmlns:r="`+officeRelNS+`"`, 1)
	chart = strings.Replace(chart, "</c:chartSpace>", `<c:externalData r:id="data1"><c:autoUpdate val="0"/></c:externalData></c:chartSpace>`, 1)
	return chart, buffer.Bytes()
}

func chartFixtureSeries(index int, name, column, first, second string) string {
	return fmt.Sprintf(`<c:ser><c:idx val="%d"/><c:order val="%d"/>
<c:tx><c:strRef><c:f>'Q1 Data'!$%s$1</c:f><c:strCache><c:ptCount val="1"/><c:pt idx="0"><c:v>%s</c:v></c:pt></c:strCache></c:strRef></c:tx>
<c:cat><c:strRef><c:f>'Q1 Data'!$A$2:$A$3</c:f><c:strCache><c:ptCount val="2"/><c:pt idx="0"><c:v>January</c:v></c:pt><c:pt idx="1"><c:v>February</c:v></c:pt></c:strCache></c:strRef></c:cat>
<c:val><c:numRef><c:f>'Q1 Data'!$%s$2:$%s$3</c:f><c:numCache><c:formatCode>General</c:formatCode><c:ptCount val="2"/><c:pt idx="0"><c:v>%s</c:v></c:pt><c:pt idx="1"><c:v>%s</c:v></c:pt></c:numCache></c:numRef></c:val></c:ser>`,
		index, index, column, name, column, column, first, second)
}

func chartWorkbookFixture(t *testing.T, chart string, workbook []byte, relation string, shared bool) (*Session, string) {
	t.Helper()
	drawing := strings.Replace(chartTitleDrawing, `<wp:inline>`, `<wp:inline><wp:extent cx="3657600" cy="2438400"/><wp:docPr id="1" name="Q1 chart"/><wp:cNvGraphicFramePr/>`, 1)
	_, filename := chartDocument(t, `<w:p><w:r><w:t>Keep before</w:t></w:r>`+drawing+`</w:p>`, chart, relation)
	rewritePackage(t, filename, func(name string, data []byte) []byte {
		switch name {
		case seriesWorkbookPath:
			return workbook
		case "[Content_Types].xml":
			return []byte(strings.Replace(string(data), "</Types>", `<Default Extension="xlsx" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"/></Types>`, 1))
		case documentRelationships:
			if shared {
				return []byte(strings.Replace(string(data), "</Relationships>", `<Relationship Id="alsoSource" Type="`+officeRelNS+`/package" Target="embeddings/source.xlsx"/></Relationships>`, 1))
			}
		}
		return data
	}, nil)
	s, err := Open(context.Background(), filename)
	if err != nil {
		t.Fatal(err)
	}
	return s, filename
}

func TestEmbeddedChartValueUpdatesCacheAndWorksheetAtomically(t *testing.T) {
	for _, kind := range []string{"bar", "line"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			chart, workbook := makeChartSeriesFixture(t, kind)
			s, filename := chartWorkbookFixture(t, chart, workbook, embeddedChartData, false)
			original := fileBytes(t, filename)
			before := s.pkg
			view := mustSnapshot(t, s)
			run := view.Blocks[0].Paragraph.Runs[1]
			if len(run.Object.ChartSeries) != 2 || run.Object.ChartSeries[0].Name != "North" || run.Object.ChartSeries[1].Name != "South" || !slices.Equal(run.Object.ChartSeries[1].Values, []string{"12", "14"}) {
				t.Fatalf("editable chart series missing: %+v", run.Object)
			}
			second := 1
			input := ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{{Type: "update_chart_value", TargetID: run.ID,
				ChartValue: &ChartValueEdit{Series: &second, Point: &second, ExpectedValue: "14", Value: "25.25"},
			}}}
			next, err := s.Apply(ctx, input, "ai")
			if err != nil || next.Revision != view.Revision+1 || next.Sequence != view.Sequence+1 {
				t.Fatalf("chart changes must commit once: %v", err)
			}
			reopened, err := Open(ctx, filename)
			if err != nil {
				t.Fatal(err)
			}
			after := reopened.pkg
			if got := mustSnapshot(t, reopened).Blocks[0].Paragraph.Runs[1].Object.ChartSeries; len(got) != 2 || !slices.Equal(got[0].Values, []string{"7", "3.5"}) || !slices.Equal(got[1].Values, []string{"12", "25.25"}) {
				t.Fatalf("native chart values after reopening: %#v", got)
			}
			for _, part := range before.parts {
				name := part.header.Name
				switch name {
				case seriesChartPath:
					want := strings.Replace(chart, `>14</c:v>`, `>25.25</c:v>`, 1)
					if string(after.partData(name, nil)) != want {
						t.Fatal("chart cache edit modified unselected XML")
					}
				case seriesWorkbookPath:
					beforeParts := chartWorkbookParts(t, workbook)
					afterParts := chartWorkbookParts(t, after.partData(name, nil))
					if len(beforeParts) != len(afterParts) {
						t.Fatal("embedded workbook part count changed")
					}
					for name, data := range beforeParts {
						want := data
						if name == "xl/worksheets/sheet1.xml" {
							want = bytes.Replace(data, []byte(">14</v>"), []byte(">25.25</v>"), 1)
						}
						if !bytes.Equal(want, afterParts[name]) {
							t.Fatalf("embedded workbook changed unexpected bytes in %s", name)
						}
					}
				default:
					if !bytes.Equal(part.data, after.partData(name, nil)) {
						t.Fatalf("chart value changed unrelated DOCX part %s", name)
					}
				}
			}
			historyRestore(t, reopened, "undo")
			if !bytes.Equal(original, fileBytes(t, filename)) {
				t.Fatal("atomic undo did not restore the original chart and workbook")
			}
		})
	}
}

func TestEmbeddedChartValueRejectsUnsupportedOrAmbiguousNativeData(t *testing.T) {
	chart, workbook := makeChartSeriesFixture(t, "bar")
	formulaWorkbook := rewriteChartWorkbook(t, workbook, "xl/worksheets/sheet2.xml", func(data []byte) []byte {
		return bytes.Replace(data, []byte("</sheetData>"), []byte(`<row r="2"><c r="A2"><f>'Q1 Data'!C3</f><v>14</v></c></row></sheetData>`), 1)
	})
	for _, tc := range []struct {
		name, chart, relation string
		workbook              []byte
		shared                bool
	}{
		{"shared workbook", chart, embeddedChartData, workbook, true},
		{"external workbook", chart, `<Relationship Id="data1" Type="` + officeRelNS + `/package" Target="https://example.invalid/source.xlsx" TargetMode="External"/>`, workbook, false},
		{"unsupported formula", strings.Replace(chart, `$C$2:$C$3`, `$C$2,$C$3`, 1), embeddedChartData, workbook, false},
		{"overlapping category", strings.Replace(chart, `$A$2:$A$3`, `$C$2:$C$3`, 1), embeddedChartData, workbook, false},
		{"cached workbook mismatch", strings.Replace(chart, `>14</c:v>`, `>99</c:v>`, 1), embeddedChartData, workbook, false},
		{"dependent worksheet formula", chart, embeddedChartData, formulaWorkbook, false},
		{"invalid inner package", chart, embeddedChartData, []byte("not XML"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, filename := chartWorkbookFixture(t, tc.chart, tc.workbook, tc.relation, tc.shared)
			original := fileBytes(t, filename)
			view := mustSnapshot(t, s)
			run := view.Blocks[0].Paragraph.Runs[1]
			if len(run.Object.ChartSeries) != 0 || len(run.Object.ChartValues) != 0 || len(run.Object.ChartCachedSeries) != 0 {
				t.Fatal("ambiguous non-Writer chart exposed unsupported data")
			}
			second := 1
			input := ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{{Type: "update_chart_value", TargetID: run.ID,
				ChartValue: &ChartValueEdit{Series: &second, Point: &second, ExpectedValue: "14", Value: "25"},
			}}}
			if _, err := s.Apply(context.Background(), input, "ai"); err == nil || !bytes.Equal(original, fileBytes(t, filename)) || mustSnapshot(t, s).Revision != view.Revision {
				t.Fatal("rejected chart changed stored bytes or revision")
			}
		})
	}
}

func TestWriterInternalChartSeriesAreExplainedAndRemainReadOnly(t *testing.T) {
	chart, workbook := makeChartSeriesFixture(t, "bar")
	writerRefs := strings.NewReplacer(
		"'Q1 Data'!$B$1", "label 0",
		"'Q1 Data'!$C$1", "label 1",
		"'Q1 Data'!$A$2:$A$3", "categories",
		"'Q1 Data'!$B$2:$B$3", "0",
		"'Q1 Data'!$C$2:$C$3", "1",
	)
	writerChart := strings.Replace(writerRefs.Replace(chart), "</c:chartSpace>", "<c:extLst/></c:chartSpace>", 1)
	titleStart, titleEnd := strings.Index(writerChart, "<c:title>"), strings.Index(writerChart, "</c:title>")+len("</c:title>")
	if titleStart < 0 || titleEnd <= titleStart {
		t.Fatal("chart has no expected title")
	}
	untitled := writerChart[:titleStart] + writerChart[titleEnd:]
	for _, tc := range []struct {
		name, chart, relation                      string
		sharedChart, titleEditable, reason, caches bool
	}{
		{"ordinary Writer output", writerChart, embeddedChartData, false, true, true, true},
		{"untitled", untitled, embeddedChartData, false, false, true, true},
		{"rich title", strings.Replace(writerChart, "</a:r></a:p>", "</a:r><a:r><a:t> and expenses</a:t></a:r></a:p>", 1), embeddedChartData, false, false, true, true},
		{"shared chart", writerChart, embeddedChartData, true, false, true, true},
		{"mixed internal and worksheet refs", strings.Replace(writerChart, "<c:f>0</c:f>", "<c:f>'Q1 Data'!$B$2:$B$3</c:f>", 1), embeddedChartData, false, true, true, true},
		{"sparse cache", strings.Replace(writerChart, `<c:pt idx="1"><c:v>14</c:v></c:pt>`, "", 1), embeddedChartData, false, true, true, false},
		{"external chart data", writerChart, `<Relationship Id="data1" Type="` + officeRelNS + `/package" Target="https://example.invalid/source.xlsx" TargetMode="External"/>`, false, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session, filename := chartWorkbookFixture(t, tc.chart, workbook, tc.relation, false)
			if tc.sharedChart {
				rewritePackage(t, filename, func(name string, data []byte) []byte {
					if name == "word/document.xml" {
						drawing := strings.Replace(chartTitleDrawing, `<wp:inline>`, `<wp:inline><wp:extent cx="3657600" cy="2438400"/><wp:docPr id="2" name="Second use"/><wp:cNvGraphicFramePr/>`, 1)
						return []byte(strings.Replace(string(data), "</w:p>", drawing+"</w:p>", 1))
					}
					return data
				}, nil)
				var err error
				session, err = Open(context.Background(), filename)
				if err != nil {
					t.Fatal(err)
				}
			}
			original := fileBytes(t, filename)
			view := mustSnapshot(t, session)
			for _, run := range view.Blocks[0].Paragraph.Runs[1:] {
				object := run.Object
				if object == nil || object.Editable != tc.titleEditable ||
					(object.ChartValueReadOnly == chartInternalSeriesReferences) != tc.reason ||
					len(object.ChartSeries) != 0 || len(object.ChartValues) != 0 {
					t.Fatalf("unexpected Writer chart capabilities: %+v", object)
				}
				if tc.caches {
					if len(object.ChartCachedSeries) != 2 || object.ChartCachedSeries[0].Name != "North" ||
						!slices.Equal(object.ChartCachedSeries[0].Values, []string{"7", "3.5"}) ||
						!slices.Equal(object.ChartCachedSeries[1].Values, []string{"12", "14"}) {
						t.Fatalf("unexpected Writer chart caches: %+v", object.ChartCachedSeries)
					}
				} else if len(object.ChartCachedSeries) != 0 {
					t.Fatal("unsupported chart cache was displayed")
				}
				second := 1
				input := ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{{
					Type: "update_chart_value", TargetID: run.ID, ChartValue: &ChartValueEdit{
						Series: &second, Point: &second, ExpectedValue: "14", Value: "25",
					},
				}}}
				if _, err := session.Apply(context.Background(), input, "ai"); err == nil || !bytes.Equal(original, fileBytes(t, filename)) || mustSnapshot(t, session).Revision != view.Revision {
					t.Fatal("an unmapped internal series write affected the source or revision")
				}
			}
		})
	}
}

func chartWorkbookParts(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	parts := make(map[string][]byte, len(reader.File))
	for _, part := range reader.File {
		file, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		payload, err := io.ReadAll(file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[part.Name] = payload
	}
	return parts
}

func rewriteChartWorkbook(t *testing.T, data []byte, name string, update func([]byte) []byte) []byte {
	t.Helper()
	parts := chartWorkbookParts(t, data)
	parts[name] = update(parts[name])
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	for key, part := range parts {
		file, err := writer.Create(key)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = file.Write(part); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}
