package docx

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestMoveInlineShapeOnlySwapsDedicatedParagraph(t *testing.T) {
	ctx := context.Background()
	above := `<w:p><w:r><w:rPr><w:b/></w:rPr><w:t>Above line</w:t></w:r></w:p>`
	middle := `<w:p><w:r><w:t>Middle</w:t></w:r></w:p>`
	below := `<w:p><w:r><w:t>Below rectangle</w:t></w:r></w:p>`
	line := `<w:p><w:pPr><w:jc w:val="center"/></w:pPr>` + inlineLine(1, LineSizeEdit{WidthEMU: 914400, HeightEMU: 457200}) + `</w:p>`
	rectangle := `<w:p>` + inlineRectangle(2) + `</w:p>`
	gap := "\n  "
	alternate := `<w:p><mc:AlternateContent xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"><mc:Fallback><w:r><w:t>Alternate content</w:t></w:r></mc:Fallback></mc:AlternateContent></w:p>`
	s, filename := withDocument(t, bodyXML(above+gap+line+middle+rectangle+gap+below+alternate))
	pkg, original := s.pkg, fileBytes(t, filename)
	view := mustSnapshot(t, s)
	move := func(snapshot Snapshot, index int, direction string) (Snapshot, ApplyInput) {
		t.Helper()
		run := snapshot.Blocks[index].Paragraph.Runs[0]
		if run.Object == nil || direction == "up" && !run.Object.MoveShapeUp || direction == "down" && !run.Object.MoveShapeDown {
			t.Fatalf("%s movement should be offered: %+v", direction, run.Object)
		}
		input := ApplyInput{SessionID: snapshot.ID, BaseRevision: snapshot.Revision, Operations: []Operation{
			{Type: "move_shape_" + direction, TargetID: run.ID},
		}}
		result, err := s.Apply(ctx, input, "human")
		if err != nil || result.Revision != snapshot.Revision+1 || result.Sequence != snapshot.Sequence+1 {
			t.Fatalf("move shape %s: revision=%d: %v", direction, result.Revision, err)
		}
		return result, input
	}
	view, _ = move(view, 1, "up")
	view, stale := move(view, 3, "down")
	if view.Blocks[0].Paragraph.Runs[0].Object.MoveShapeUp || view.Blocks[4].Paragraph.Runs[0].Object.MoveShapeDown {
		t.Fatal("document boundary still offered a move")
	}
	if _, err := s.Apply(ctx, stale, "ai"); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale move returned %v", err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	if want := bodyXML(line + gap + above + middle + below + gap + rectangle + alternate); string(reopened.pkg.document) != want {
		t.Fatal("movement changed bytes outside the dedicated paragraph positions")
	}
	for _, part := range pkg.parts {
		if name := part.header.Name; name != "word/document.xml" && !bytes.Equal(part.data, reopened.pkg.partData(name, nil)) {
			t.Fatalf("movement changed unrelated part %s", name)
		}
	}
	historyRestore(t, reopened, "undo")
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo did not restore original package bytes")
	}
}

func TestMoveInlineShapeRejectsProtectedBoundariesAndInvalidFields(t *testing.T) {
	text := `<w:p><w:r><w:t>Plain</w:t></w:r></w:p>`
	shape := inlineRectangle(3)
	line := `<w:p>` + shape + `</w:p>`
	for _, tc := range []struct {
		name, body     string
		paragraph, run int
	}{
		{"beginning", line + text, 0, 0},
		{"caption", text + line + `<w:p><w:pPr><w:pStyle w:val="Caption"/></w:pPr><w:r><w:t>Caption</w:t></w:r></w:p>`, 1, 0},
		{"page boundary", `<w:p><w:pPr><w:pageBreakBefore/></w:pPr><w:r><w:t>Next page</w:t></w:r></w:p>` + line, 1, 0},
		{"section boundary", `<w:p><w:pPr><w:sectPr/></w:pPr></w:p>` + line, 1, 0},
		{"mixed shape paragraph", text + `<w:p><w:r><w:t>Keep text</w:t></w:r>` + shape + `</w:p>`, 1, 1},
		{"active bookmark", `<w:p><w:bookmarkStart w:id="1" w:name="inside"/></w:p>` + text + line + `<w:p><w:bookmarkEnd w:id="1"/></w:p>`, 2, 0},
		{"permission ranges", `<w:p><w:permStart w:id="1"/></w:p>` + text + line + `<w:p><w:permEnd w:id="1"/></w:p>`, 2, 0},
		{"ordinary text target", text + text, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, filename := withDocument(t, bodyXML(tc.body))
			view := mustSnapshot(t, s)
			original := fileBytes(t, filename)
			run := view.Blocks[tc.paragraph].Paragraph.Runs[tc.run]
			if run.Object != nil && run.Object.MoveShapeUp {
				t.Fatal("protected shape move was offered")
			}
			input := ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{{Type: "move_shape_up", TargetID: run.ID}}}
			if _, err := s.Apply(context.Background(), input, "ai"); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
				t.Fatal("invalid movement changed the original document")
			}
		})
	}

	s, filename := withDocument(t, bodyXML(text+line))
	view := mustSnapshot(t, s)
	original := fileBytes(t, filename)
	move := Operation{Type: "move_shape_up", TargetID: view.Blocks[1].Paragraph.Runs[0].ID}
	withText := move
	withText.Text = "unexpected"
	for _, operations := range [][]Operation{{withText}, {move, move}} {
		input := ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: operations}
		if _, err := s.Apply(context.Background(), input, "ai"); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
			t.Fatal("invalid operation shape changed the original document")
		}
	}
}
