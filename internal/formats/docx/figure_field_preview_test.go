package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestWriterFigureFieldProjectsOnlyItsReadOnlyResult(t *testing.T) {
	for _, table := range []bool{false, true} {
		name := "body"
		caption := writerCaptionMoveFields
		if table {
			name = "cell"
			caption = `<w:tbl><w:tblGrid><w:gridCol w:w="3900"/></w:tblGrid><w:tr><w:tc>` +
				caption + `</w:tc></w:tr></w:tbl>`
		}
		t.Run(name, func(t *testing.T) {
			s, path := withDocument(t, bodyXML(caption+writerCaptionMoveReference))
			original := fileBytes(t, path)
			v := mustSnapshot(t, s)
			paragraph := v.Blocks[0].Paragraph
			if table {
				paragraph = &v.Blocks[0].Rows[0].Cells[0].Paragraphs[0]
			}
			if paragraph.StructureEditable || len(paragraph.Runs) != 3 ||
				paragraph.Runs[0].Text != "그림 " || paragraph.Runs[1].Text != "1" ||
				paragraph.Runs[2].Text != ". Numbered picture witness" || paragraph.Runs[1].Editable {
				t.Fatalf("field code or edit access leaked into projected caption: %+v", paragraph.Runs)
			}
			if len(v.Bookmarks) != 1 || !v.Bookmarks[0].Figure || v.Bookmarks[0].ParagraphID != paragraph.ID {
				t.Fatalf("did not project the validated figure bookmark: %+v", v.Bookmarks)
			}
			var link *LinkInfo
			if len(v.Blocks[1].Paragraph.Runs) != 2 || !v.Blocks[1].Paragraph.Runs[0].Editable {
				t.Fatal("reference left visible markers or lost editable neighboring text")
			}
			for _, run := range v.Blocks[1].Paragraph.Runs {
				if run.Text == "1" {
					link = run.Link
				}
			}
			if link == nil || link.Bookmark != "FoloomFigure1" {
				t.Fatalf("REF no longer links to its caption: %+v", link)
			}
			_, err := s.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
				{Type: "replace_run_text", TargetID: paragraph.Runs[1].ID, ExpectedText: "1", Text: "9"},
			}}, "ai")
			if err == nil || !bytes.Equal(original, fileBytes(t, path)) {
				t.Fatalf("displaying the result exposed a write: %v", err)
			}
		})
	}
}

func TestWriterFigureFieldKeepsUnknownOrProtectedMarkers(t *testing.T) {
	const ambiguousID = `<w:p><w:bookmarkStart w:id="0" w:name="Other"/><w:r><w:t>Other</w:t></w:r><w:bookmarkEnd w:id="0"/></w:p>`
	for _, test := range []struct{ name, caption, tail string }{
		{"non-figure", strings.Replace(writerCaptionMoveFields, "SEQ Figure", "SEQ Other", 1), ""},
		{"locked", strings.Replace(writerCaptionMoveFields, `w:fldCharType="begin"`, `w:fldCharType="begin" w:fldLock="1"`, 1), ""},
		{"malformed", strings.Replace(writerCaptionMoveFields, `w:fldCharType="separate"`, `w:fldCharType="end"`, 1), ""},
		{"invalid cache", strings.Replace(writerCaptionMoveFields, "<w:t>1</w:t>", "<w:t>unknown</w:t>", 1), ""},
		{"ambiguous bookmark", writerCaptionMoveFields, ambiguousID},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, path := withDocument(t, bodyXML(test.caption+test.tail))
			original := fileBytes(t, path)
			v := mustSnapshot(t, s)
			p := v.Blocks[0].Paragraph
			if p.StructureEditable || len(p.Runs) <= 3 || !bytes.Equal(original, fileBytes(t, path)) {
				t.Fatalf("unverified field was hidden, made editable, or changed package: %+v", p.Runs)
			}
			for _, bm := range v.Bookmarks {
				if bm.Figure {
					t.Fatal("unknown field was exposed as a numbered figure")
				}
			}
		})
	}
}
