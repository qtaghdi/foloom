package docx

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"testing"
)

const captionPeerWidth = `<w:tcPr><w:tcW w:w="2400" w:type="dxa"/></w:tcPr>`
const captionFixedGrid = `<w:tblPr><w:tblLayout w:type="fixed"/></w:tblPr><w:tblGrid><w:gridCol w:w="2400"/><w:gridCol w:w="2400"/></w:tblGrid>`

func captionPeerFixture(t *testing.T, row, grid, peerProps, vacancy string) (*Session, string) {
	t.Helper()
	body := `<w:tbl>` + grid + `<w:tr>` + row + `<w:tc>` + captionPeerWidth +
		"<w:p/>\n" + writerCaptionMoveFields + `</w:tc><w:tc>` + peerProps + vacancy + `</w:tc></w:tr></w:tbl>` + writerCaptionMoveReference
	session, path := withDocument(t, bodyXML(body))
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	v := mustSnapshot(t, session)
	_, err := session.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
		{Type: "update_image", TargetID: v.Blocks[0].Rows[0].Cells[0].Paragraphs[0].ID,
			Image: &ImageEdit{Action: "insert", Base64: base64.StdEncoding.EncodeToString(picture.Bytes()), WidthEMU: 914400, Alt: "Figure to move"}},
	}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	return session, path
}

func TestMoveFigureCaptionToAdjacentEmptyTableCell(t *testing.T) {
	ctx := context.Background()
	session, path := captionPeerFixture(t, "", captionFixedGrid, captionPeerWidth, "<w:p><w:r><w:rPr/></w:r></w:p>")
	original := fileBytes(t, path)
	base := session.pkg
	before := mustSnapshot(t, session)
	run := nativePictureAt(before, true, 0)
	if run.Picture == nil || !run.Picture.MoveCaptionNextCell || run.Picture.MoveCaptionPreviousCell {
		t.Fatalf("supported neighboring vacancy not exposed: %+v", run.Picture)
	}
	input := ApplyInput{SessionID: before.ID, BaseRevision: before.Revision, Operations: []Operation{
		{Type: "move_picture_caption_next_cell", TargetID: run.ID},
	}}
	moved, err := session.Apply(ctx, input, "ai")
	if err != nil {
		t.Fatal(err)
	}
	current := fileBytes(t, path)
	cells := moved.Blocks[0].Rows[0].Cells
	if len(cells[0].Paragraphs) != 1 || len(cells[1].Paragraphs) != 2 {
		t.Fatalf("picture or caption did not move into the right cell: %d %d", len(cells[0].Paragraphs), len(cells[1].Paragraphs))
	}
	picture := cells[1].Paragraphs[0].Runs[0]
	if picture.Picture == nil || picture.Picture.Alt != "Figure to move" || picture.Picture.MoveCaptionNextCell ||
		!picture.Picture.MoveCaptionPreviousCell {
		t.Fatalf("inverse movement unavailable: %+v", picture.Picture)
	}
	root, err := parseXML(session.pkg.document)
	if err != nil {
		t.Fatal(err)
	}
	row := root.child("body").child("tbl").child("tr")
	if row.children[0].has("drawing") || !row.children[1].has("drawing") ||
		!row.children[1].has("bookmarkStart") || !row.children[1].has("bookmarkEnd") ||
		!bytes.Contains(session.pkg.document, []byte(writerCaptionMoveReference)) {
		t.Fatal("caption bookmark did not move with the picture or changed its reference")
	}
	for _, part := range base.parts {
		name := part.header.Name
		if name != "word/document.xml" && !bytes.Equal(part.data, session.pkg.partData(name, nil)) {
			t.Fatalf("unrelated part changed: %s", name)
		}
	}
	if _, err := session.Apply(ctx, input, "ai"); !errors.Is(err, ErrRevisionConflict) || !bytes.Equal(current, fileBytes(t, path)) {
		t.Fatalf("stale revision changed the file: %v", err)
	}
	reopened, err := Open(ctx, path)
	if err != nil || mustSnapshot(t, reopened).Blocks[0].Rows[0].Cells[1].Paragraphs[0].Runs[0].Picture == nil {
		t.Fatalf("moved picture lost on reopening: %v", err)
	}
	historyRestore(t, session, "undo")
	if !bytes.Equal(original, fileBytes(t, path)) {
		t.Fatal("undo did not restore exact original bytes")
	}
	redo := historyRestore(t, session, "redo")
	if !bytes.Equal(current, fileBytes(t, path)) {
		t.Fatal("redo did not restore exact edited bytes")
	}
	_, err = session.Apply(ctx, ApplyInput{SessionID: redo.ID, BaseRevision: redo.Revision, Operations: []Operation{
		{Type: "move_picture_caption_previous_cell", TargetID: redo.Blocks[0].Rows[0].Cells[1].Paragraphs[0].Runs[0].ID},
	}}, "ai")
	if err != nil || !bytes.Equal(base.document, session.pkg.document) {
		t.Fatalf("moving into the previous cell did not restore original XML: %v", err)
	}
}

func TestMoveFigureCaptionRejectsUnsupportedCellBoundaries(t *testing.T) {
	for _, item := range []struct{ name, row, grid, props, vacancy string }{
		{"occupied", "", captionFixedGrid, captionPeerWidth, `<w:p><w:r><w:t>Witness</w:t></w:r></w:p>`},
		{"unequal", "", captionFixedGrid, `<w:tcPr><w:tcW w:w="3000" w:type="dxa"/></w:tcPr>`, "<w:p/>"},
		{"autofit", "", `<w:tblGrid><w:gridCol w:w="2400"/><w:gridCol w:w="2400"/></w:tblGrid>`, captionPeerWidth, "<w:p/>"},
		{"fixed height", `<w:trPr><w:trHeight w:val="2400" w:hRule="exact"/></w:trPr>`, captionFixedGrid, captionPeerWidth, "<w:p/>"},
		{"hidden markup", "", captionFixedGrid, captionPeerWidth, "<w:p/><!-- owner unclear -->"},
	} {
		t.Run(item.name, func(t *testing.T) {
			s, path := captionPeerFixture(t, item.row, item.grid, item.props, item.vacancy)
			v := mustSnapshot(t, s)
			before := fileBytes(t, path)
			run := nativePictureAt(v, true, 0)
			if run.Picture == nil || run.Picture.MoveCaptionNextCell {
				t.Fatalf("unsupported cell boundary exposed: %+v", run.Picture)
			}
			_, err := s.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
				{Type: "move_picture_caption_next_cell", TargetID: run.ID},
			}}, "ai")
			if err == nil || !bytes.Equal(before, fileBytes(t, path)) {
				t.Fatalf("unsupported move changed document: %v", err)
			}
		})
	}
}
