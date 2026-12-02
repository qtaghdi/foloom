package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestTextBoxMovementAndRemovalPreserveParagraphAndUndo(t *testing.T) {
	ctx := context.Background()
	before := `<w:p><w:r><w:t>before</w:t></w:r></w:p>`
	box := inlineTextBox(1, "상자 내용")
	boxParagraph := `<w:p><w:pPr><w:jc w:val="center"/></w:pPr>` + box + `</w:p>`
	after := `<w:p><w:r><w:t>after</w:t></w:r></w:p>`
	s, filename := withDocument(t, bodyXML(before+boxParagraph+after))
	original := fileBytes(t, filename)
	initial := mustSnapshot(t, s)
	run := initial.Blocks[1].Paragraph.Runs[0]
	if run.Object == nil || !run.Object.MoveShapeUp || !run.Object.MoveShapeDown || !run.Object.DeleteEditable {
		t.Fatalf("dedicated text-box capabilities not projected: %+v", run.Object)
	}
	moved, err := s.Apply(ctx, ApplyInput{SessionID: initial.ID, BaseRevision: initial.Revision, Operations: []Operation{
		{Type: "move_shape_up", TargetID: run.ID},
	}}, "human")
	if err != nil || string(s.pkg.document) != bodyXML(boxParagraph+before+after) {
		t.Fatalf("text box or neighbor changed rather than moving intact: %s (%v)", s.pkg.document, err)
	}
	movedPackage := fileBytes(t, filename)
	current := moved.Blocks[0].Paragraph.Runs[0]
	if current.Object == nil || current.Object.MoveShapeUp || !current.Object.MoveShapeDown || !current.Object.DeleteEditable {
		t.Fatalf("unexpected moved text-box capabilities: %+v", current.Object)
	}
	_, err = s.Apply(ctx, ApplyInput{SessionID: moved.ID, BaseRevision: moved.Revision, Operations: []Operation{
		{Type: "delete_textbox", TargetID: current.ID},
	}}, "human")
	if err != nil || string(s.pkg.document) != bodyXML(strings.Replace(boxParagraph, box, "", 1)+before+after) {
		t.Fatalf("removal did not preserve the paragraph and neighbors: %s (%v)", s.pkg.document, err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(movedPackage, fileBytes(t, filename)) {
		t.Fatal("undo did not restore the relocated box")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo did not restore the original package")
	}
}

func TestTextBoxStructureKeepsComplexAndReferencedContent(t *testing.T) {
	ctx := context.Background()
	box := inlineTextBox(1, "박스")
	paragraph := func(s string) string { return "<w:p>" + s + "</w:p>" }
	cases := []struct {
		name, fixture string
		delete        bool
	}{
		{"content beside box", paragraph(`<w:r><w:t>keep</w:t></w:r>` + box), true},
		{"paired fallback", paragraph(mirroredBoxXML("박스", "박스")), false},
		{"bookmark range", paragraph(`<w:bookmarkStart w:id="7" w:name="keep"/>` + box + `<w:bookmarkEnd w:id="7"/>`), false},
		{"related drawing", paragraph(strings.Replace(box, `name="Text Box 1"/>`, `name="Text Box 1"><a:hlinkClick xmlns:r="`+officeRelNS+`" r:id="rId1"/></wp:docPr>`, 1)), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, filename := withDocument(t, bodyXML(paragraph(`<w:r><w:t>before</w:t></w:r>`)+tc.fixture))
			content := fileBytes(t, filename)
			snapshot := mustSnapshot(t, s)
			var run Run
			for _, r := range snapshot.Blocks[1].Paragraph.Runs {
				if r.Object != nil && r.Object.Kind == "textbox" {
					run = r
				}
			}
			if run.Object == nil || run.Object.MoveShapeUp || run.Object.MoveShapeDown || run.Object.DeleteEditable != tc.delete {
				t.Fatalf("unexpected complex text box capabilities: %+v", run.Object)
			}
			for _, operation := range []string{"move_shape_up", "delete_textbox"} {
				_, err := s.Apply(ctx, ApplyInput{SessionID: snapshot.ID, BaseRevision: snapshot.Revision, Operations: []Operation{
					{Type: operation, TargetID: run.ID},
				}}, "human")
				if operation == "delete_textbox" && tc.delete {
					if err != nil || !strings.Contains(string(s.pkg.document), "<w:t>keep</w:t>") {
						t.Fatal("could not remove the text box alone")
					}
				} else if err == nil || !bytes.Equal(content, fileBytes(t, filename)) {
					t.Fatalf("unsupported %s changed the package", operation)
				}
			}
		})
	}
}
