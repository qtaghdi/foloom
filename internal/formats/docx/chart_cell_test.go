package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

var chartCellTable = `<w:tbl><w:tblPr><w:tblW w:w="8400" w:type="dxa"/><w:tblLayout w:type="fixed"/><w:tblCellMar><w:start w:w="108" w:type="dxa"/><w:end w:w="108" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid><w:gridCol w:w="6000"/><w:gridCol w:w="2400"/></w:tblGrid><w:tr><w:tc><w:tcPr><w:tcW w:w="6000" w:type="dxa"/><w:tcBorders/></w:tcPr><w:p>` +
	chartDeleteDrawing + `</w:p></w:tc><w:tc><w:tcPr><w:tcW w:w="2400" w:type="dxa"/></w:tcPr><w:p><w:r><w:t>Peer witness</w:t></w:r></w:p></w:tc></w:tr></w:tbl>`

func chartCellRun(view Snapshot) Run {
	return view.Blocks[0].Rows[0].Cells[0].Paragraphs[0].Runs[0]
}

func TestChartCellOperationsKeepNativePartsAndRespectTheCell(t *testing.T) {
	body := strings.Replace(chartCellTable, "<w:p>", `<w:p><w:pPr><w:pStyle w:val="Normal"/></w:pPr>`, 1)
	_, path := chartDocument(t, body, chartTitlePart, embeddedChartData)
	rewritePackage(t, path, func(name string, raw []byte) []byte {
		if name == documentRelationships {
			return []byte(strings.Replace(string(raw), "</Relationships>", `<Relationship Id="styles" Type="`+officeRelNS+`/styles" Target="styles.xml"/></Relationships>`, 1))
		}
		return raw
	}, map[string][]byte{"word/styles.xml": []byte(`<w:styles xmlns:w="` + wordNS + `"><w:style w:type="paragraph" w:styleId="Normal"><w:name w:val="Normal"/></w:style></w:styles>`)})
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	initial := fileBytes(t, path)
	base := s.pkg
	v := mustSnapshot(t, s)
	run := chartCellRun(v)
	const limit = (6000 - 216) * 635
	if run.Object == nil || !run.Object.Editable || !run.Object.DeleteEditable || run.Object.ChartFrame == nil || run.Object.ChartFrame.MaxWidthEMU != limit ||
		run.Object.MoveChartUp || run.Object.MoveChartDown {
		t.Fatalf("chart capability did not match the fixed cell: %+v", run.Object)
	}
	apply := func(view Snapshot, op Operation) (Snapshot, error) {
		return s.Apply(context.Background(), ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{op}}, "ai")
	}
	excess := limit + 1
	if _, err := apply(v, Operation{Type: "resize_chart", TargetID: run.ID, ChartWidthEMU: &excess}); err == nil || !bytes.Equal(initial, fileBytes(t, path)) {
		t.Fatal("resize exceeded fixed cell width")
	}
	width := 1828800
	resized, err := apply(v, Operation{Type: "resize_chart", TargetID: run.ID, ChartWidthEMU: &width})
	if err != nil {
		t.Fatal(err)
	}
	run = chartCellRun(resized)
	if run.Object.ChartFrame.WidthEMU != width || run.Object.ChartFrame.HeightEMU != 1219200 {
		t.Fatalf("chart aspect ratio or extent changed unexpectedly: %+v", run.Object.ChartFrame)
	}
	for _, part := range base.parts {
		name := part.header.Name
		if name != "word/document.xml" && !bytes.Equal(part.data, s.pkg.partData(name, nil)) {
			t.Fatalf("resize changed unrelated chart or document part %s", name)
		}
	}
	resizedDocument := bytes.Clone(s.pkg.document)
	title, err := apply(resized, Operation{Type: "update_chart_title", TargetID: run.ID, ExpectedText: "Old title", Text: "Cell chart title"})
	if err != nil || chartCellRun(title).Object.Text != "Cell chart title" {
		t.Fatalf("cell chart title update failed: %v", err)
	}
	if !bytes.Equal(resizedDocument, s.pkg.document) {
		t.Fatal("title update changed the table or chart placement")
	}
	beforeDelete := s.pkg
	deleted, err := apply(title, Operation{Type: "delete_chart", TargetID: chartCellRun(title).ID})
	if err != nil || chartCellRun(deleted).Object != nil || deleted.Blocks[0].Rows[0].Cells[1].Paragraphs[0].Runs[0].Text != "Peer witness" {
		t.Fatalf("delete did not safely retain both cells: %v", err)
	}
	for _, part := range beforeDelete.parts {
		name := part.header.Name
		if name != "word/document.xml" && !bytes.Equal(part.data, s.pkg.partData(name, nil)) {
			t.Fatalf("deleting a placement changed part %s", name)
		}
	}
	for range 3 {
		historyRestore(t, s, "undo")
	}
	if !bytes.Equal(initial, fileBytes(t, path)) {
		t.Fatal("history did not restore exact initial bytes")
	}
}

func TestChartCellKeepsUnprovenLayoutReadOnly(t *testing.T) {
	for _, variant := range []struct{ name, old, new string }{
		{"auto width", `w:type="fixed"`, `w:type="autofit"`},
		{"unknown margin", `w:start w:w="108"`, `w:top w:w="108"`},
		{"nonmatching grid", `<w:gridCol w:w="6000"/>`, `<w:gridCol w:w="5900"/>`},
		{"protected merged cell", `<w:tcBorders/>`, `<w:vMerge/>`},
		{"fixed row height", `<w:tr>`, `<w:tr><w:trPr><w:trHeight w:val="3000" w:hRule="exact"/></w:trPr>`},
		{"paragraph indentation", `<w:p>`, `<w:p><w:pPr><w:ind w:start="240"/></w:pPr>`},
	} {
		t.Run(variant.name, func(t *testing.T) {
			s, path := chartDocument(t, strings.Replace(chartCellTable, variant.old, variant.new, 1), chartTitlePart, embeddedChartData)
			before := fileBytes(t, path)
			v := mustSnapshot(t, s)
			run := chartCellRun(v)
			if run.Object == nil || run.Object.Editable || run.Object.ChartFrame != nil || run.Object.DeleteEditable {
				t.Fatalf("unsafe layout exposed editing: %+v", run.Object)
			}
			_, err := s.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
				{Type: "delete_chart", TargetID: run.ID},
			}}, "ai")
			if err == nil || !bytes.Equal(before, fileBytes(t, path)) {
				t.Fatal("unproven layout accepted a write")
			}
		})
	}
}
