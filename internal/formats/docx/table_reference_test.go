package docx

import (
	"bytes"
	"context"
	"testing"
)

func TestTableCaptionReferenceKeepsItsTargetAndRenumbers(t *testing.T) {
	ctx := context.Background()
	anchor := `<w:p><w:r><w:t>See table </w:t></w:r></w:p>`
	first := captionableTable("First table")
	second := captionableTable("Revenue data")
	session, filename := withDocument(t, bodyXML(anchor+first+second+anchor))
	original := fileBytes(t, filename)
	apply := func(snapshot Snapshot, operation Operation) (Snapshot, error) {
		return session.Apply(ctx, ApplyInput{SessionID: snapshot.ID, BaseRevision: snapshot.Revision, Operations: []Operation{operation}}, "human")
	}
	before := mustSnapshot(t, session)
	captioned, err := apply(before, Operation{Type: "update_table", TargetID: before.Blocks[2].ID, Table: &TableEdit{Action: "insert_caption", Caption: "Revenue plan"}})
	if err != nil {
		t.Fatal(err)
	}
	target := captioned.Blocks[3]
	if target.TableCaptionReference != "표 1. Revenue plan" || target.TableCaptionReferenceProtected {
		t.Fatal("unexpected caption reference eligibility", target)
	}
	reference := Operation{Type: "update_reference", TargetID: captioned.Blocks[0].ID, Reference: &ReferenceEdit{Action: "insert_table_ref", TableID: target.ID}}
	for _, bad := range []string{before.Blocks[2].ID, captioned.Blocks[1].ID} {
		previous := fileBytes(t, filename)
		altered := reference
		altered.Reference = &ReferenceEdit{Action: "insert_table_ref", TableID: bad}
		if _, err := apply(captioned, altered); err == nil {
			t.Fatal("stale or uncaptioned table accepted")
		}
		if !bytes.Equal(previous, fileBytes(t, filename)) || mustSnapshot(t, session).Revision != captioned.Revision {
			t.Fatal("refusal changed package or revision")
		}
	}
	snapshot, err := apply(captioned, reference)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Bookmarks) != 1 || !snapshot.Bookmarks[0].Table || snapshot.Bookmarks[0].ParagraphID != snapshot.Blocks[2].Paragraph.ID {
		t.Fatal("new bookmark must navigate to the caption", snapshot.Bookmarks)
	}
	run := snapshot.Blocks[0].Paragraph.Runs[1]
	if run.Link == nil || !run.Link.Field || run.Link.Bookmark != snapshot.Bookmarks[0].Name || run.Text != "1" {
		t.Fatal("native reference did not project", run)
	}
	if !snapshot.Blocks[3].TableCaptionReferenceProtected {
		t.Fatal("linked table does not warn before deletion")
	}
	if _, err := apply(snapshot, Operation{Type: "update_table", TargetID: snapshot.Blocks[3].ID, Table: &TableEdit{Action: "delete"}}); err == nil {
		t.Fatal("linked table deletion orphaned the reference")
	}

	reference.TargetID, reference.Reference.TableID = snapshot.Blocks[4].ID, snapshot.Blocks[3].ID
	twice, err := apply(snapshot, reference)
	if err != nil || len(twice.Bookmarks) != 1 {
		t.Fatal("reference to an existing caption must share a bookmark", twice.Bookmarks, err)
	}
	reordered, err := apply(twice, Operation{Type: "update_table", TargetID: twice.Blocks[1].ID, Table: &TableEdit{Action: "insert_caption", Caption: "Earlier table"}})
	if err != nil {
		t.Fatal(err)
	}
	if reordered.Blocks[0].Paragraph.Runs[1].Text != "2" || reordered.Blocks[5].Paragraph.Runs[1].Text != "2" {
		t.Fatal("dependent references were not renumbered in the view")
	}
	root, err := parseXML(session.pkg.document)
	if err != nil {
		t.Fatal(err)
	}
	cached := 0
	anyWordField(root, func(field *node, _ string) bool {
		if kind, name, _ := bookmarkFieldTarget(field); kind == "REF" && name == snapshot.Bookmarks[0].Name &&
			field.child("r").child("t").text.String() == "2" {
			cached++
		}
		return false
	})
	if cached != 2 {
		t.Fatal("dependent references were not recached together", cached)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	if mustSnapshot(t, reopened).Blocks[0].Paragraph.Runs[1].Text != "2" {
		t.Fatal("renumbered reference did not survive reopen")
	}
	for range 4 {
		historyRestore(t, reopened, "undo")
	}
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("history did not restore original")
	}
}

func TestReferenceToWriterStyleTableCaptionDoesNotRewriteTheSequence(t *testing.T) {
	seq := `<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> SEQ Table \* ARABIC </w:instrText></w:r>` +
		`<w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>9</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r>`
	caption := `<w:p><w:pPr><w:keepNext/></w:pPr><w:r><w:t>Table </w:t></w:r>` + seq + `<w:r><w:t>. Costs</w:t></w:r></w:p>`
	destination := `<w:p><w:r><w:t>Reference: </w:t></w:r></w:p>`
	ctx := context.Background()
	s, path := withDocument(t, bodyXML(destination+caption+captionableTable("Cost data")))
	before := mustSnapshot(t, s)
	result, err := s.Apply(ctx, ApplyInput{SessionID: before.ID, BaseRevision: before.Revision, Operations: []Operation{
		{Type: "update_reference", TargetID: before.Blocks[0].ID, Reference: &ReferenceEdit{Action: "insert_table_ref", TableID: before.Blocks[2].ID}},
	}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(s.pkg.document, []byte(seq)) || result.Blocks[0].Paragraph.Runs[1].Text != "9" {
		t.Fatal("reference insertion changed the imported sequence or selected the wrong cache")
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if !mustSnapshot(t, reopened).Blocks[2].TableCaptionReferenceProtected {
		t.Fatal("table lost its reference after reopening")
	}
}
