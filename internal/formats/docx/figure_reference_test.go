package docx

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestFigureReferencesFollowRenumberingAndKeepCaptionEditable(t *testing.T) {
	ctx := context.Background()
	s, filename := withDocument(t, bodyXML(
		`<w:p/><w:p><w:r><w:t>Paragraph between figures</w:t></w:r></w:p><w:p/>`+
			`<w:p><w:r><w:t>See figure </w:t></w:r></w:p><w:p><w:r><w:t>Compare figure </w:t></w:r></w:p>`))
	save := func(session *Session, v Snapshot, ops ...Operation) (Snapshot, error) {
		return session.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: ops}, "human")
	}
	v := mustSnapshot(t, s)
	var pixels bytes.Buffer
	if err := png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	picture := &ImageEdit{Action: "insert", Base64: base64.StdEncoding.EncodeToString(pixels.Bytes())}
	v, err := save(s, v, Operation{Type: "update_image", TargetID: v.Blocks[0].ID, Image: picture},
		Operation{Type: "update_image", TargetID: v.Blocks[2].ID, Image: picture})
	if err != nil {
		t.Fatal(err)
	}
	uncaptioned := v.Blocks[0].Paragraph.Runs[0]
	firstPackage := fileBytes(t, filename)
	ref := func(destination, fig string) Operation {
		return Operation{Type: "update_reference", TargetID: destination, Reference: &ReferenceEdit{Action: "insert_figure_ref", FigureID: fig}}
	}
	if _, err := save(s, v, ref(v.Blocks[3].ID, uncaptioned.ID)); err == nil || !bytes.Equal(firstPackage, fileBytes(t, filename)) {
		t.Fatal("unidentified caption produced a reference")
	}
	v, err = save(s, v, Operation{Type: "insert_picture_caption", TargetID: v.Blocks[2].Paragraph.Runs[0].ID, Text: "Selected illustration"})
	if err != nil {
		t.Fatal(err)
	}
	selected := v.Blocks[2].Paragraph.Runs[0]
	if !selected.Picture.CaptionReference {
		t.Fatal("supported numbered caption was not offered as a reference")
	}
	baseline := fileBytes(t, filename)
	firstRef := ref(v.Blocks[4].ID, selected.ID)
	if _, err := save(s, v, firstRef, firstRef); err == nil || !bytes.Equal(baseline, fileBytes(t, filename)) {
		t.Fatal("compound figure reference modified the file")
	}
	v, err = save(s, v, firstRef)
	if err != nil {
		t.Fatal(err)
	}
	referenced := fileBytes(t, filename)
	if _, err := save(s, v, ref(v.Blocks[5].ID, selected.ID)); err == nil || !bytes.Equal(referenced, fileBytes(t, filename)) {
		t.Fatal("reference accepted a stale picture ID")
	}
	v, err = save(s, v, ref(v.Blocks[5].ID, v.Blocks[2].Paragraph.Runs[0].ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Bookmarks) != 1 || !v.Bookmarks[0].Figure {
		t.Fatal("multiple references did not share one generated bookmark")
	}
	name := v.Bookmarks[0].Name
	v, err = save(s, v, Operation{Type: "edit_picture_caption", TargetID: v.Blocks[2].Paragraph.Runs[0].ID,
		ExpectedText: "Selected illustration", Text: "Updated illustration"})
	if err != nil {
		t.Fatal(err)
	}
	if !v.Blocks[2].Paragraph.Runs[0].Picture.MoveCaptionUp {
		t.Fatal("adding a reference disabled supported caption movement")
	}
	v, err = save(s, v, Operation{Type: "move_picture_caption_up", TargetID: v.Blocks[2].Paragraph.Runs[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	beforeRenumbering := fileBytes(t, filename)
	v, err = save(s, v, Operation{Type: "insert_picture_caption", TargetID: v.Blocks[0].Paragraph.Runs[0].ID, Text: "Earlier illustration"})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	v = mustSnapshot(t, reopened)
	for _, block := range v.Blocks[len(v.Blocks)-2:] {
		run := block.Paragraph.Runs[1]
		if run.Link == nil || run.Link.Bookmark != name || run.Link.RefreshNeeded || run.Text != "2" {
			t.Fatal("reference did not display its current saved figure number", run)
		}
	}
	if v.Bookmarks[0].ParagraphID != v.Blocks[3].Paragraph.ID ||
		v.Blocks[3].Paragraph.Runs[2].Text != ". Updated illustration" ||
		v.Blocks[3].Paragraph.Runs[1].Text != "2" {
		t.Fatal("moving and renumbering did not preserve the caption target")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(fileBytes(t, filename), beforeRenumbering) {
		t.Fatal("undo did not restore the exact pre-renumbering package")
	}
}

func TestWriterCellFigureReferenceProjectsRenumberedBookmark(t *testing.T) {
	const caption = `<w:p><w:pPr><w:pStyle w:val="Normal"/></w:pPr><w:r><w:t xml:space="preserve">그림 </w:t></w:r>
<w:bookmarkStart w:id="0" w:name="FoloomFigure1"/><w:r><w:fldChar w:fldCharType="begin"/></w:r>
<w:r><w:instrText xml:space="preserve"> SEQ Figure \* ARABIC </w:instrText></w:r>
<w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>2</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r>
<w:bookmarkEnd w:id="0"/><w:r><w:t>. Cell caption</w:t></w:r></w:p>`
	const ref = `<w:p><w:r><w:t xml:space="preserve">See cell figure </w:t></w:r><w:r><w:fldChar w:fldCharType="begin"/></w:r>
<w:r><w:instrText xml:space="preserve"> REF FoloomFigure1 \h </w:instrText></w:r>
<w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>2</w:t></w:r>
<w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`
	for _, name := range []string{"resaved", "locked", "duplicate ID"} {
		t.Run(name, func(t *testing.T) {
			source := caption
			tail := ref
			if name == "locked" {
				source = strings.Replace(source, `w:fldCharType="begin"`, `w:fldCharType="begin" w:fldLock="1"`, 1)
			}
			if name == "duplicate ID" {
				tail += `<w:p><w:bookmarkStart w:id="0" w:name="Another"/><w:r><w:t>Other</w:t></w:r><w:bookmarkEnd w:id="0"/></w:p>`
			}
			s, _ := withDocument(t, bodyXML(`<w:tbl><w:tblGrid><w:gridCol w:w="3900"/></w:tblGrid><w:tr><w:tc>`+
				source+`</w:tc></w:tr></w:tbl>`+tail))
			v := mustSnapshot(t, s)
			var run Run
			for _, projected := range v.Blocks[1].Paragraph.Runs {
				if projected.Text == "2" {
					run = projected
				}
			}
			if name != "resaved" {
				if run.Link != nil {
					t.Fatal("protected caption exposed a reference", run)
				}
				return
			}
			captionID := v.Blocks[0].Rows[0].Cells[0].Paragraphs[0].ID
			if len(v.Bookmarks) != 1 || v.Bookmarks[0].ParagraphID != captionID || run.Link == nil ||
				run.Link.Bookmark != "FoloomFigure1" || run.Text != "2" || v.Blocks[0].TableEditable {
				t.Fatal("Writer reference did not resolve the cell caption", v.Bookmarks, v.Blocks[1].Paragraph.Runs)
			}
		})
	}
}
