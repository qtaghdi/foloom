package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestMoveCommentParagraphPreservesRangeIdentityAndThread(t *testing.T) {
	ctx := context.Background()
	const before = `<w:p><w:r><w:t>before</w:t></w:r></w:p>`
	const start = `<w:p xmlns:w14="` + word2010NS + `" w14:paraId="00000021"><w:r><w:rPr><w:b/></w:rPr><w:t>commented text</w:t></w:r></w:p>`
	const after = `<w:p><w:r><w:t>after</w:t></w:r></w:p>`
	s, filename := withDocument(t, bodyXML(before+start+after))
	view := mustSnapshot(t, s)
	apply := func(view Snapshot, op Operation) (Snapshot, error) {
		return s.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{op}}, "human")
	}
	view, err := apply(view, Operation{Type: "add_comment", TargetID: view.Blocks[1].ID, Comment: &CommentEdit{Text: "Root review"}})
	if err != nil {
		t.Fatal(err)
	}
	commentID := view.Comments[0].ID
	view, err = apply(view, Operation{Type: "reply_comment", TargetID: commentID, Comment: &CommentEdit{Text: "Review reply"}})
	if err != nil {
		t.Fatal(err)
	}
	view, err = apply(view, Operation{Type: "resolve_comment", TargetID: commentID})
	if err != nil {
		t.Fatal(err)
	}
	if p := view.Blocks[1].Paragraph; !p.MoveCommentUp || !p.MoveCommentDown || p.Anchor != "00000021" {
		t.Fatal("safe commented paragraph was not advertised", p)
	}
	original, originalPackage := fileBytes(t, filename), s.pkg
	root, err := parseXML(s.pkg.document)
	if err != nil {
		t.Fatal(err)
	}
	p := root.child("body").children[1]
	commentedXML := append([]byte(nil), s.pkg.document[p.start:p.end]...)
	move := Operation{Type: "move_comment_up", TargetID: view.Blocks[1].ID}
	afterMove, err := apply(view, move)
	if err != nil {
		t.Fatal(err)
	}
	if p := afterMove.Blocks[0].Paragraph; p.Anchor != "00000021" || p.MoveCommentUp || !p.MoveCommentDown {
		t.Fatal("safe movement changed the native anchor or boundary", p)
	}
	comments := afterMove.Comments
	if len(comments) != 2 || comments[0].ID != commentID || comments[0].ParagraphID != afterMove.Blocks[0].ID ||
		!comments[0].Resolved || comments[1].ParentID != commentID || comments[1].Text != "Review reply" {
		t.Fatal("comment anchor or thread changed", comments)
	}
	if !bytes.Contains(s.pkg.document, commentedXML) {
		t.Fatal("movement rewrote the exact commented paragraph XML")
	}
	for _, part := range originalPackage.parts {
		if part.header.Name != "word/document.xml" && !bytes.Equal(part.data, s.pkg.partData(part.header.Name, nil)) {
			t.Fatal("unrelated part changed", part.header.Name)
		}
	}
	moved := fileBytes(t, filename)
	if _, err := apply(view, move); err == nil || !bytes.Equal(moved, fileBytes(t, filename)) {
		t.Fatal("stale movement changed the package")
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot := mustSnapshot(t, reopened); snapshot.Comments[0].ParagraphID != snapshot.Blocks[0].ID {
		t.Fatal("comment did not reopen at the moved location")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo must restore the exact initial package")
	}
}

func TestCommentParagraphMovementRefusesAmbiguousRanges(t *testing.T) {
	const a = `<w:p><w:commentRangeStart w:id="0"/><w:r><w:t>commented</w:t></w:r><w:commentRangeEnd w:id="0"/><w:r><w:commentReference w:id="0"/></w:r></w:p>`
	const b = `<w:p><w:r><w:t>next</w:t></w:r></w:p>`
	comments := []byte(`<w:comments xmlns:w="` + wordNS + `"><w:comment w:id="0" w:author="Other"><w:p><w:r><w:t>Review</w:t></w:r></w:p></w:comment></w:comments>`)
	relationships := []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="comments" Type="` + officeRelNS + `/comments" Target="comments.xml"/></Relationships>`)
	for _, tc := range []struct {
		name, body string
		comments   []byte
	}{
		{"split range", strings.Replace(a, `<w:commentRangeEnd`, `</w:p><w:p><w:commentRangeEnd`, 1) + b, comments},
		{"missing reference", strings.Replace(a, `<w:r><w:commentReference w:id="0"/></w:r>`, "", 1) + b, comments},
		{"duplicate aliases", a + b + `<w:p><w:r><w:commentReference w:id="00"/></w:r></w:p>`, comments},
		{"missing comments part", a + b, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, filename := withDocument(t, bodyXML(tc.body))
			if tc.comments != nil {
				rewritePackage(t, filename, func(_ string, b []byte) []byte { return b }, map[string][]byte{
					"word/comments.xml": tc.comments, "word/_rels/document.xml.rels": relationships,
				})
			}
			s, err := Open(context.Background(), filename)
			if err != nil {
				t.Fatal(err)
			}
			view := mustSnapshot(t, s)
			original := fileBytes(t, filename)
			if view.Blocks[0].Paragraph.MoveCommentDown {
				t.Fatal("ambiguous range advertised movement")
			}
			_, err = s.Apply(context.Background(), ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
				{Type: "move_comment_down", TargetID: view.Blocks[0].ID},
			}}, "ai")
			if err == nil || !bytes.Equal(original, fileBytes(t, filename)) || mustSnapshot(t, s).Revision != view.Revision {
				t.Fatal("rejected movement changed bytes or revision")
			}
		})
	}
}
