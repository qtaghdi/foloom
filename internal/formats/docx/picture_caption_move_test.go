package docx

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"testing"
)

func TestCaptionedPictureMovesInsideItsTableCell(t *testing.T) {
	ctx := context.Background()
	const beforeText = `<w:p><w:r><w:t>Before the image</w:t></w:r></w:p>`
	const afterText = `<w:p><w:r><w:t>After the image</w:t></w:r></w:p>`
	const neighbor = `<w:tc><w:p><w:r><w:t>Independent cell</w:t></w:r></w:p></w:tc>`
	const outsideFigure = `<w:p><w:r><w:t>그림 </w:t></w:r><w:fldSimple w:instr="SEQ Figure \* ARABIC"><w:r><w:t>1</w:t></w:r></w:fldSimple><w:r><w:t>. Body caption</w:t></w:r></w:p>`
	const table = `<w:tbl><w:tblGrid><w:gridCol w:w="3900"/><w:gridCol w:w="3000"/></w:tblGrid><w:tr><w:tc>` +
		beforeText + "\n  <w:p/>\n  " + afterText + `</w:tc>` + neighbor + `</w:tr></w:tbl>`
	s, filename := withDocument(t, bodyXML(table+outsideFigure+
		`<w:p><w:r><w:t xml:space="preserve">See cell figure </w:t></w:r></w:p>`))
	cell := func(v Snapshot) []Paragraph { return v.Blocks[0].Rows[0].Cells[0].Paragraphs }
	save := func(v Snapshot, ops ...Operation) (Snapshot, error) {
		return s.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: ops}, "human")
	}
	v := mustSnapshot(t, s)
	var pixels bytes.Buffer
	if err := png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	v, err := save(v, Operation{Type: "update_image", TargetID: cell(v)[1].ID,
		Image: &ImageEdit{Action: "insert", Base64: base64.StdEncoding.EncodeToString(pixels.Bytes()), Alt: "Table image"}})
	if err != nil {
		t.Fatal(err)
	}
	if picture := cell(v)[1].Runs[0].Picture; picture.MoveCaptionUp || picture.MoveCaptionDown {
		t.Fatal("uncaptioned cell image offered caption movement")
	}
	v, err = save(v, Operation{Type: "insert_picture_caption", TargetID: cell(v)[1].Runs[0].ID, Text: "Table caption"})
	if err != nil {
		t.Fatal(err)
	}
	beforeReference := fileBytes(t, filename)
	picture := cell(v)[1].Runs[0]
	if !picture.Picture.MoveCaptionUp || !picture.Picture.MoveCaptionDown || !picture.Picture.CaptionReference {
		t.Fatal("caption did not offer the local move and reference")
	}
	v, err = save(v, Operation{Type: "update_reference", TargetID: v.Blocks[2].ID, Reference: &ReferenceEdit{
		Action: "insert_figure_ref", FigureID: picture.ID,
	}})
	if err != nil {
		t.Fatal(err)
	}
	picture = cell(v)[1].Runs[0]
	checkReference := func(v Snapshot, captionIndex int) {
		t.Helper()
		link := v.Blocks[2].Paragraph.Runs[1]
		if len(v.Bookmarks) != 1 || !v.Bookmarks[0].Figure || v.Bookmarks[0].ParagraphID != cell(v)[captionIndex].ID ||
			link.Link == nil || link.Link.Bookmark != v.Bookmarks[0].Name || link.Text != "1" ||
			v.Blocks[0].TableEditable {
			t.Fatal("reference did not follow the caption or exposed general table structure edits", link)
		}
	}
	checkReference(v, 2)
	original := fileBytes(t, filename)
	baseline := bytes.Clone(s.pkg.document)

	up := Operation{Type: "move_picture_caption_up", TargetID: picture.ID}
	if _, err := save(v, up, up); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("compound caption move changed the original")
	}
	stale := v
	v, err = save(v, up)
	if err != nil {
		t.Fatal(err)
	}
	picture = cell(v)[0].Runs[0]
	checkReference(v, 1)
	if v.Revision != stale.Revision+1 || picture.Picture.Alt != "Table image" ||
		picture.Picture.MoveCaptionUp || !picture.Picture.MoveCaptionDown ||
		cell(v)[1].Runs[1].Text != "1" || cell(v)[2].Runs[0].Text != "Before the image" ||
		cell(v)[3].Runs[0].Text != "After the image" || v.Blocks[1].Paragraph.Runs[1].Text != "2" ||
		!bytes.Contains(s.pkg.document, []byte(neighbor)) {
		t.Fatal("cell move lost the picture, sequence or adjacent paragraphs")
	}
	moved := fileBytes(t, filename)
	if _, err := save(stale, up); err == nil || !bytes.Equal(moved, fileBytes(t, filename)) {
		t.Fatal("stale caption move changed the package")
	}
	if _, err := save(v, Operation{Type: "move_picture_caption_up", TargetID: picture.ID}); err == nil ||
		!bytes.Equal(moved, fileBytes(t, filename)) {
		t.Fatal("cross-cell caption move was accepted")
	}
	oldPkg, err := loadPackage(original)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range oldPkg.parts {
		if name := part.header.Name; name != "word/document.xml" &&
			!bytes.Equal(part.data, s.pkg.partData(name, nil)) {
			t.Fatalf("move changed unrelated package member %s", name)
		}
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	s = reopened
	v = mustSnapshot(t, s)
	picture = cell(v)[0].Runs[0]
	if picture.Picture.Caption != "Table caption" {
		t.Fatal("caption association did not survive reopening")
	}
	checkReference(v, 1)
	if refreshed, _, err := s.Picture(ctx, picture.ID); err != nil || !bytes.Equal(refreshed, pixels.Bytes()) {
		t.Fatalf("reopened relationship did not resolve to the original image: %v", err)
	}
	v, err = save(v, Operation{Type: "move_picture_caption_down", TargetID: picture.ID})
	if err != nil || !bytes.Equal(baseline, s.pkg.document) {
		t.Fatalf("inverse move did not restore the document: %v", err)
	}
	v, err = save(v, Operation{Type: "move_picture_caption_down", TargetID: cell(v)[1].Runs[0].ID})
	if err != nil || cell(v)[2].Runs[0].Picture.MoveCaptionDown || cell(v)[3].Runs[1].Text != "1" {
		t.Fatalf("caption can cross the cell end: %v", err)
	}
	for index := 0; index < 3; index++ {
		historyRestore(t, s, "undo")
	}
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("history did not restore exact original bytes")
	}
	historyRestore(t, s, "undo")
	if !bytes.Equal(beforeReference, fileBytes(t, filename)) {
		t.Fatal("reference undo did not restore the original table package")
	}
}
