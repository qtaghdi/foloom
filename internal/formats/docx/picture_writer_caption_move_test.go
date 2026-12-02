package docx

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"
)

const writerCaptionMovePrefix = `<w:p><w:r><w:t>Before figure</w:t></w:r></w:p>`
const writerCaptionMoveSuffix = `<w:p><w:r><w:t>After figure</w:t></w:r></w:p>`
const writerCaptionMoveFields = `<w:p><w:r><w:t xml:space="preserve">그림 </w:t></w:r>
<w:bookmarkStart w:id="0" w:name="FoloomFigure1"/><w:r><w:fldChar w:fldCharType="begin"/></w:r>
<w:r><w:instrText xml:space="preserve"> SEQ Figure </w:instrText></w:r>
<w:r><w:instrText xml:space="preserve">\* ARABIC </w:instrText></w:r>
<w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>1</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r>
<w:bookmarkEnd w:id="0"/><w:r><w:t>. Numbered picture witness</w:t></w:r></w:p>`
const writerCaptionMoveReference = `<w:p><w:r><w:t xml:space="preserve">See figure </w:t></w:r>
<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> REF FoloomFigure1 \h </w:instrText></w:r>
<w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>1</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`

func writerCaptionMoveSource(t *testing.T, inCell bool, prefix, caption string) (*Session, string) {
	t.Helper()
	const marker = "<w:p/>"
	candidate := prefix + marker + caption + writerCaptionMoveSuffix
	if inCell {
		candidate = `<w:tbl><w:tblGrid><w:gridCol w:w="3900"/><w:gridCol w:w="3000"/></w:tblGrid><w:tr><w:tc>` +
			candidate + `</w:tc><w:tc><w:p><w:r><w:t>Unchanged cell</w:t></w:r></w:p></w:tc></w:tr></w:tbl>`
	}
	session, path := withDocument(t, bodyXML(candidate+writerCaptionMoveReference))
	var media bytes.Buffer
	if err := png.Encode(&media, image.NewRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	view := mustSnapshot(t, session)
	dest := view.Blocks[1].ID
	if inCell {
		dest = view.Blocks[0].Rows[0].Cells[0].Paragraphs[1].ID
	}
	if _, err := session.Apply(context.Background(), ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
		{Type: "update_image", TargetID: dest, Image: &ImageEdit{Action: "insert", Base64: base64.StdEncoding.EncodeToString(media.Bytes()), WidthEMU: 914400, Alt: "Writer image proof"}},
	}}, "human"); err != nil {
		t.Fatal(err)
	}
	return session, path
}

func nativePictureAt(view Snapshot, inCell bool, paragraph int) Run {
	for _, run := range func() []Run {
		if inCell {
			return view.Blocks[0].Rows[0].Cells[0].Paragraphs[paragraph].Runs
		}
		return view.Blocks[paragraph].Paragraph.Runs
	}() {
		if run.Picture != nil && run.Picture.Preview {
			return run
		}
	}
	return Run{}
}

func TestWriterFigureMovePreservesComplexSequenceAndReference(t *testing.T) {
	for _, setup := range []struct {
		name   string
		inCell bool
	}{{"body", false}, {"cell", true}} {
		t.Run(setup.name, func(t *testing.T) {
			ctx := context.Background()
			s, path := writerCaptionMoveSource(t, setup.inCell, writerCaptionMovePrefix, writerCaptionMoveFields)
			original := fileBytes(t, path)
			before := mustSnapshot(t, s)
			run := nativePictureAt(before, setup.inCell, 1)
			if run.Picture == nil || !run.Picture.MoveCaptionUp || !run.Picture.MoveCaptionDown ||
				run.Picture.CaptionEditable || (setup.inCell && before.Blocks[0].TableEditable) {
				t.Fatalf("unexpected native movement capability: %+v", run.Picture)
			}
			base := s.pkg
			op := Operation{Type: "move_picture_caption_up", TargetID: run.ID}
			input := ApplyInput{SessionID: before.ID, BaseRevision: before.Revision, Operations: []Operation{op}}
			result, err := s.Apply(ctx, input, "ai")
			if err != nil || result.Revision != before.Revision+1 {
				t.Fatalf("native pair did not move: %v", err)
			}
			initial := string(base.document)
			start := strings.Index(initial, writerCaptionMovePrefix)
			pairStart := start + len(writerCaptionMovePrefix)
			pairEnd := strings.Index(initial, writerCaptionMoveFields) + len(writerCaptionMoveFields)
			if want := initial[:start] + initial[pairStart:pairEnd] + initial[start:pairStart] + initial[pairEnd:]; want != string(s.pkg.document) {
				t.Fatal("only the adjacent picture/SEQ and text paragraphs may be swapped")
			}
			moved := nativePictureAt(result, setup.inCell, 0)
			if moved.Picture == nil || moved.Picture.MoveCaptionUp || !moved.Picture.MoveCaptionDown {
				t.Fatal("moved pair can cross a container boundary")
			}
			committed := fileBytes(t, path)
			if _, err := s.Apply(ctx, input, "ai"); !errors.Is(err, ErrRevisionConflict) || !bytes.Equal(committed, fileBytes(t, path)) {
				t.Fatal("stale move changed the file")
			}
			for _, part := range base.parts {
				name := part.header.Name
				if name != "word/document.xml" && !bytes.Equal(part.data, s.pkg.partData(name, nil)) {
					t.Fatalf("unrelated part changed: %s", name)
				}
			}
			reopened, err := Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			if picture := nativePictureAt(mustSnapshot(t, reopened), setup.inCell, 0).Picture; picture == nil || !picture.MoveCaptionDown {
				t.Fatal("reopened pair lost its movement capability")
			}
			historyRestore(t, reopened, "undo")
			if !bytes.Equal(original, fileBytes(t, path)) {
				t.Fatal("undo lost the original Writer-style package")
			}
		})
	}
}

func TestWriterFigureMoveRejectsUnsafeComplexCaptions(t *testing.T) {
	for name, change := range map[string][2]string{
		"not a figure":       {"SEQ Figure", "SEQ Table"},
		"wrong field result": {"<w:t>1</w:t>", "<w:t>text</w:t>"},
		"foreign bookmark":   {"FoloomFigure1", "UnrelatedMark"},
		"mixed field types":  {"fldCharType=\"separate\"", "fldCharType=\"begin\""},
	} {
		t.Run(name, func(t *testing.T) {
			s, path := writerCaptionMoveSource(t, false, writerCaptionMovePrefix, strings.Replace(writerCaptionMoveFields, change[0], change[1], 1))
			view := mustSnapshot(t, s)
			run := nativePictureAt(view, false, 1)
			if run.Picture == nil || run.Picture.MoveCaptionUp || run.Picture.MoveCaptionDown {
				t.Fatalf("unsupported field offered move: %+v", run.Picture)
			}
			original := fileBytes(t, path)
			if _, err := s.Apply(context.Background(), ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
				{Type: "move_picture_caption_up", TargetID: run.ID},
			}}, "ai"); err == nil || !bytes.Equal(original, fileBytes(t, path)) {
				t.Fatal("protected caption move changed bytes")
			}
		})
	}
}
