package docx

import (
	"bytes"
	"context"
	"testing"
)

func TestResizeSmartArtScalesOnlyFrameAndCacheAndRestoresBytes(t *testing.T) {
	ctx := context.Background()
	s, filename := createPlacementDocument(t)
	view := mustSnapshot(t, s)
	before, baseline := fileBytes(t, filename), s.pkg
	run := view.Blocks[0].Paragraph.Runs[1]
	old := run.Object.SmartArtFrame
	if old == nil {
		t.Fatal("supported authored placement should expose frame dimensions")
	}
	width := processInsertWidth * 3 / 4
	operation := Operation{Type: "resize_smartart", TargetID: run.ID, SmartArtWidthEMU: &width}
	next, err := s.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{operation}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	updated := next.Blocks[0].Paragraph.Runs[1].Object
	if updated.SmartArtFrame == nil || updated.SmartArtFrame.WidthEMU != width ||
		updated.SmartArtFrame.HeightEMU != processInsertHeight*3/4 ||
		updated.SmartArt.Items[0] != "First" || next.Blocks[1].Paragraph.Runs[0].Object.SmartArtFrame.WidthEMU != old.WidthEMU {
		t.Fatalf("resize changed labels/other placement or did not preserve proportion: %+v", updated)
	}
	draw := s.pkg.partData("word/diagrams/foloom-drawing.xml", nil)
	if !bytes.Contains(draw, []byte(`sz="825"`)) || !bytes.Contains(draw, []byte(`cx="1490426"`)) {
		t.Fatal("expected cached shape and text sizes to scale")
	}
	for _, part := range baseline.parts {
		if part.header.Name != "word/document.xml" && part.header.Name != "word/diagrams/foloom-drawing.xml" &&
			!bytes.Equal(part.data, s.pkg.partData(part.header.Name, nil)) {
			t.Fatalf("resize modified %s", part.header.Name)
		}
	}
	for _, values := range [][2]string{{"Finish", "Next"}, {"Next", "Last"}} {
		run := next.Blocks[0].Paragraph.Runs[1]
		next, err = s.Apply(ctx, ApplyInput{SessionID: next.ID, BaseRevision: next.Revision, Operations: []Operation{{
			Type: "update_smartart_structure", TargetID: run.ID,
			SmartArtStructure: &SmartArtStructureEdit{Action: "append", ExpectedLast: values[0], Label: values[1]},
		}}}, "human")
		if err != nil {
			t.Fatal(err)
		}
	}
	if current := s.pkg.partData("word/diagrams/foloom-drawing.xml", nil); bytes.Contains(current, []byte(`sz="825"`)) {
		t.Fatal("after the frame is resized, adding steps must still adapt authored label sizes")
	}
	historyRestore(t, s, "undo")
	historyRestore(t, s, "undo")
	historyRestore(t, s, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("SmartArt resize undo did not restore the original bytes")
	}
}

func TestSmartArtResizeRejectsCacheWithoutExplicitLabelSize(t *testing.T) {
	ctx := context.Background()
	_, filename := createPlacementDocument(t)
	rewritePackage(t, filename, func(name string, data []byte) []byte {
		if name == "word/diagrams/foloom-drawing.xml" {
			return bytes.Replace(data, []byte(` sz="1100"`), nil, 1)
		}
		return data
	}, nil)
	s, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	before := fileBytes(t, filename)
	view := mustSnapshot(t, s)
	run := view.Blocks[0].Paragraph.Runs[1]
	if run.Object == nil || run.Object.SmartArtFrame != nil || !run.Object.DeleteEditable {
		t.Fatal("unsupported font must protect only resizing")
	}
	width := processInsertWidth * 3 / 4
	_, err = s.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
		{Type: "resize_smartart", TargetID: run.ID, SmartArtWidthEMU: &width},
	}}, "ai")
	if err == nil || !bytes.Equal(before, fileBytes(t, filename)) || mustSnapshot(t, s).Revision != view.Revision {
		t.Fatal("refused native resize changed bytes or revision")
	}
}
