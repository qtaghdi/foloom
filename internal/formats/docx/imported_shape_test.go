package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func directAnchoredLine(t *testing.T) string {
	t.Helper()
	line := inlineLine(2, LineSizeEdit{WidthEMU: 1524000, HeightEMU: 457200})
	open := `<wp:anchor distT="0" distB="0" distL="0" distR="0" simplePos="0" relativeHeight="1" behindDoc="0" locked="0" layoutInCell="1" allowOverlap="0"><wp:simplePos x="0" y="0"/><wp:positionH relativeFrom="column"><wp:posOffset>127000</wp:posOffset></wp:positionH><wp:positionV relativeFrom="paragraph"><wp:posOffset>63500</wp:posOffset></wp:positionV>`
	line = strings.Replace(line, "<wp:inline>", open, 1)
	line = strings.Replace(line, "<wp:docPr", "<wp:wrapTopAndBottom/><wp:docPr", 1)
	return strings.Replace(line, "</wp:inline>", "</wp:anchor>", 1)
}

func TestImportedShapeAnchorUpdatesOnlyTwoOffsets(t *testing.T) {
	ctx := context.Background()
	shape := directAnchoredLine(t)
	s, filename := withDocument(t, bodyXML(`<w:p><w:r><w:t>Before</w:t></w:r></w:p><w:p>`+shape+`</w:p><w:p><w:r><w:t>After</w:t></w:r></w:p>`))
	before := fileBytes(t, filename)
	v := mustSnapshot(t, s)
	run := v.Blocks[1].Paragraph.Runs[0]
	if run.Object == nil || run.Object.ImportedShape == nil {
		t.Fatalf("floating line missing: %+v", run)
	}
	preview := run.Object.ImportedShape
	if preview.Kind != "line" || preview.Anchor == nil || preview.Anchor.Wrap != "wrapTopAndBottom" ||
		preview.Anchor.Offset == nil || *preview.Anchor.Offset.HorizontalEMU != 127000 || *preview.Anchor.Offset.VerticalEMU != 63500 {
		t.Fatalf("unexpected floating line: %+v", preview)
	}
	x, y := 254000, 127000
	input := ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
		{Type: "update_shape_anchor", TargetID: run.ID, ShapeAnchor: &ShapeAnchorOffset{HorizontalEMU: &x}},
	}}
	if _, err := s.Apply(ctx, input, "human"); err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("partial anchor operation was accepted")
	}
	input.Operations[0].ShapeAnchor.VerticalEMU = &y
	x = *preview.Anchor.Limit.HorizontalEMU + 1
	if _, err := s.Apply(ctx, input, "human"); err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("out-of-page anchor operation was accepted")
	}
	x = 254000
	beforeXML := append([]byte(nil), s.pkg.document...)
	after, err := s.Apply(ctx, input, "human")
	if err != nil {
		t.Fatal(err)
	}
	expected := bytes.Replace(beforeXML, []byte(`<wp:posOffset>127000</wp:posOffset>`), []byte(`<wp:posOffset>254000</wp:posOffset>`), 1)
	expected = bytes.Replace(expected, []byte(`<wp:posOffset>63500</wp:posOffset>`), []byte(`<wp:posOffset>127000</wp:posOffset>`), 1)
	if !bytes.Equal(expected, s.pkg.document) {
		t.Fatal("anchor update changed non-position bytes")
	}
	saved := after.Blocks[1].Paragraph.Runs[0].Object.ImportedShape.Anchor.Offset
	if *saved.HorizontalEMU != x || *saved.VerticalEMU != y {
		t.Fatal("saved offsets are not visible")
	}
	historyRestore(t, s, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo did not restore original bytes")
	}
}

func TestImportedShapeProtectsMirroredWriterLineAndUnsupportedAnchors(t *testing.T) {
	fallback := `<mc:Fallback><w:pict xmlns:v="` + visualMarkupNS + `"><v:line from="0pt,-48pt" to="162pt,0pt"/></w:pict></mc:Fallback>`
	native := inlineLine(2, LineSizeEdit{WidthEMU: 2057400, HeightEMU: 609600})
	mirrored := `<w:r><mc:AlternateContent xmlns:mc="` + markupCompatNS + `" xmlns:wps="` + shapeWordNS + `"><mc:Choice Requires="wps">` +
		native + `</mc:Choice>` + fallback + `</mc:AlternateContent></w:r>`
	locked := strings.Replace(directAnchoredLine(t), `locked="0"`, `locked="1"`, 1)
	square := strings.Replace(directAnchoredLine(t), `<wp:wrapTopAndBottom/>`, `<wp:wrapSquare wrapText="bothSides"/>`, 1)
	s, filename := withDocument(t, bodyXML(`<w:p>`+mirrored+`</w:p><w:p>`+locked+`</w:p><w:p>`+square+`</w:p>`))
	v := mustSnapshot(t, s)
	before := fileBytes(t, filename)
	for index, block := range v.Blocks {
		run := block.Paragraph.Runs[0]
		if run.Object == nil || run.Object.ImportedShape == nil || run.Object.Editable || run.Object.DeleteEditable {
			t.Fatalf("drawing missing or editable: %+v", run)
		}
		view := run.Object.ImportedShape
		if index == 0 && (!view.Fallback || view.Stroke != "0F766E" || view.WidthEMU != 2057400) ||
			index > 0 && (view.Anchor == nil || view.Anchor.Offset != nil) {
			t.Fatalf("unexpected preview: %+v", view)
		}
		zero := 0
		input := ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
			{Type: "update_shape_anchor", TargetID: run.ID, ShapeAnchor: &ShapeAnchorOffset{&zero, &zero}},
		}}
		if _, err := s.Apply(context.Background(), input, "human"); err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
			t.Fatal("unsupported anchor was changed")
		}
	}
}
