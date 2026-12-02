package docx

import (
	"bytes"
	"context"
	"testing"
)

func TestWordBookmarkReferenceWithPartitionedCodeAndMergeFormat(t *testing.T) {
	const source = `<w:p><w:bookmarkStart w:id="1" w:name="_Ref249586"/><w:r><w:t>New display</w:t></w:r><w:bookmarkEnd w:id="1"/></w:p>`
	const begin = `<w:r><w:fldChar w:fldCharType="begin"/></w:r>`
	const separate = `<w:r><w:fldChar w:fldCharType="separate"/></w:r>`
	const current = `<w:r><w:rPr><w:i/></w:rPr><w:t>old display</w:t></w:r>`
	const end = `<w:r><w:fldChar w:fldCharType="end"/></w:r>`
	code := func(text string) string {
		return `<w:r><w:instrText xml:space="preserve">` + text + `</w:instrText></w:r>`
	}
	parts := begin + code("  RE") + code("F  _Ref249") + code(`586  \* `) + code(" MERGEFORMAT ") + separate
	s, filename := withDocument(t, bodyXML(source+`<w:p>`+parts+current+end+`</w:p>`))
	before := fileBytes(t, filename)
	ctx := context.Background()
	initial := mustSnapshot(t, s)
	run := initial.Blocks[1].Paragraph.Runs[6]
	if run.Link == nil || !run.Link.PlainReference || !run.Link.RefreshNeeded || !run.Italic {
		t.Fatalf("plain native reference was not projected: %#v", run)
	}
	apply := func(snap Snapshot, target string, edit ReferenceEdit) Snapshot {
		t.Helper()
		v, err := s.Apply(ctx, ApplyInput{SessionID: snap.ID, BaseRevision: snap.Revision, Operations: []Operation{
			{Type: "update_reference", TargetID: target, Reference: &edit},
		}}, "human")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	refreshed := apply(initial, run.ID, ReferenceEdit{Action: "refresh_bookmark_ref"})
	if got := refreshed.Blocks[1].Paragraph.Runs[6]; got.Text != "New display" || got.Link.RefreshNeeded ||
		!bytes.Contains(s.pkg.document, []byte(parts)) {
		t.Fatal("refresh changed the instruction or failed to update the cache")
	}
	renamed := apply(refreshed, refreshed.Bookmarks[0].ParagraphID, ReferenceEdit{Action: "rename_bookmark", Bookmark: "_Ref249586", NewBookmark: "OtherName"})
	want := begin + code("  RE") + code("F  OtherName") + code(`  \* `) + code(" MERGEFORMAT ") + separate
	if run := renamed.Blocks[1].Paragraph.Runs[6]; run.Link == nil || run.Link.Bookmark != "OtherName" ||
		!bytes.Contains(s.pkg.document, []byte(want)) {
		t.Fatal("rename failed to replace just the operand across code runs")
	}
	unlinked := apply(renamed, renamed.Bookmarks[0].ParagraphID, ReferenceEdit{Action: "delete_bookmark", Bookmark: "OtherName"})
	plain := unlinked.Blocks[1].Paragraph.Runs[0]
	if plain.Link != nil || !plain.Italic || plain.Text != "New display" || bytes.Contains(s.pkg.document, []byte("fldChar")) {
		t.Fatal("deleting the bookmark did not preserve the rendered formatting and text")
	}
	for range 3 {
		historyRestore(t, s, "undo")
	}
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo did not restore exact bytes")
	}
}

func TestBookmarkReferenceAllowsOnlyKnownNonValueChangingSwitches(t *testing.T) {
	for _, entry := range []struct {
		raw, kind string
		linked    bool
	}{
		{`REF _Ref249586 \* MERGEFORMAT`, "REF", false},
		{`REF Source \* mergeformat \H`, "REF", true},
		{`PAGEREF Source \h \* MERGEFORMAT`, "PAGEREF", true},
		{`REF Source \n \* MERGEFORMAT`, "number", false},
		{`REF Source \* Upper`, "", false},
		{`REF Source \* CHARFORMAT`, "", false},
		{`REF Source \h \h`, "", false},
		{`PAGEREF Source \n`, "", false},
		{`REF _Toc249586 \* MERGEFORMAT`, "", false},
	} {
		kind, _, linked := bookmarkFieldInstruction(entry.raw)
		if kind != entry.kind || linked != entry.linked {
			t.Errorf("%q gave %q/%v", entry.raw, kind, linked)
		}
	}
}
