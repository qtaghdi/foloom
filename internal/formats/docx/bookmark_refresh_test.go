package docx

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRefreshBookmarkReferencePersistsCurrentSourceAndUndoes(t *testing.T) {
	ctx := context.Background()
	session, filename := withDocument(t, bodyXML(`<w:p><w:bookmarkStart w:id="1" w:name="Source"/><w:r><w:t>before</w:t></w:r><w:bookmarkEnd w:id="1"/></w:p>
<w:p><w:r><w:t>See </w:t></w:r><w:fldSimple w:instr="REF Source \h"><w:r><w:rPr><w:i/></w:rPr><w:t xml:space="preserve">before</w:t></w:r></w:fldSimple>
<w:fldSimple w:instr="PAGEREF Source \h"><w:r><w:t>7</w:t></w:r></w:fldSimple></w:p>`))
	v := mustSnapshot(t, session)
	run := v.Blocks[0].Paragraph.Runs[0]
	v, err := session.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
		{Type: "replace_run_text", TargetID: run.ID, ExpectedText: run.Text, Text: "새 근거 & 범위"},
	}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	ref := v.Blocks[1].Paragraph.Runs[1]
	if ref.Link == nil || !ref.Link.RefreshNeeded || ref.Text != "새 근거 & 범위" {
		t.Fatal("pending bookmark cache was not exposed")
	}
	page := v.Blocks[1].Paragraph.Runs[2]
	if page.Link == nil || page.Link.RefreshNeeded || page.Text != "7" {
		t.Fatal("page field was changed or exposed as a pending text reference")
	}
	before := fileBytes(t, filename)
	xml := string(session.pkg.document)
	apply := func(ops ...Operation) (Snapshot, error) {
		return session.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: ops}, "human")
	}
	op := Operation{Type: "update_reference", TargetID: ref.ID, Reference: &ReferenceEdit{Action: "refresh_bookmark_ref"}}
	_, stale := session.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision - 1, Operations: []Operation{op}}, "human")
	if !errors.Is(stale, ErrRevisionConflict) {
		t.Fatal("old base revision was accepted")
	}
	if _, err := apply(op, op); err == nil {
		t.Fatal("REF cache refresh was permitted in a batch")
	}
	wrong := op
	wrong.Reference = &ReferenceEdit{Action: "refresh_bookmark_ref", Bookmark: "source"}
	if _, err := apply(wrong); err == nil {
		t.Fatal("unexpected REF data was accepted")
	}
	wrong = op
	wrong.TargetID = page.ID
	if _, err := apply(wrong); err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("REF refresh accepted a page field or affected source bytes")
	}

	updated, err := apply(op)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	after := mustSnapshot(t, reopened).Blocks[1].Paragraph.Runs[1]
	if updated.Revision != v.Revision+1 || after.Link == nil || after.Link.RefreshNeeded || after.Text != ref.Text {
		t.Fatal("REF cache refresh did not persist")
	}
	want := strings.Replace(xml, `xml:space="preserve">before`, `xml:space="preserve">새 근거 &amp; 범위`, 1)
	if string(reopened.pkg.document) != want {
		t.Fatal("refresh changed Word code, another field, source text or cache style")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) ||
		!mustSnapshot(t, reopened).Blocks[1].Paragraph.Runs[1].Link.RefreshNeeded {
		t.Fatal("undo did not restore the old cache and pending status")
	}
}

func TestRefreshBookmarkReferenceRejectsProtectedFields(t *testing.T) {
	body := `<w:p><w:bookmarkStart w:id="1" w:name="Source"/><w:r><w:t>current</w:t></w:r><w:bookmarkEnd w:id="1"/></w:p>`
	makeField := func(code, attrs, cache string) string {
		return `<w:p><w:fldSimple w:instr="` + escapeText(code) + `"` + attrs + `><w:r><w:t>` + cache + `</w:t></w:r></w:fldSimple></w:p>`
	}
	for name, xml := range map[string]string{
		"locked":         body + makeField(`REF Source \h`, ` w:fldLock="true"`, "stale"),
		"external":       body + makeField(`INCLUDETEXT "https://example.com/word.docx"`, "", "stale"),
		"comment":        body + makeField(`REF Source \h`, "", "stale<!-- keep -->"),
		"number":         body + makeField(`REF Source \n \h`, "", "stale"),
		"page":           body + makeField(`PAGEREF Source \h`, "", "stale"),
		"missing":        body + makeField(`REF Missing \h`, "", "stale"),
		"ambiguous":      body + `<w:p><w:bookmarkStart w:id="2" w:name="source"/><w:bookmarkEnd w:id="2"/></w:p>` + makeField(`REF Source \h`, "", "stale"),
		"locked complex": body + `<w:p><w:r><w:fldChar w:fldCharType="begin" w:fldLock="true"/></w:r><w:r><w:instrText>REF Source \h</w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>stale</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`,
	} {
		t.Run(name, func(t *testing.T) {
			session, filename := withDocument(t, bodyXML(xml))
			before := fileBytes(t, filename)
			v := mustSnapshot(t, session)
			for _, run := range v.Blocks[len(v.Blocks)-1].Paragraph.Runs {
				if run.Link != nil && run.Link.RefreshNeeded {
					t.Fatal("protected REF was exposed as pending")
				}
				if _, err := session.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
					{Type: "update_reference", TargetID: run.ID, Reference: &ReferenceEdit{Action: "refresh_bookmark_ref"}},
				}}, "human"); err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
					t.Fatal("protected REF refresh changed the DOCX")
				}
			}
		})
	}
}

func TestOrphanBookmarkFieldsKeepCachedTextWithoutAnActiveTarget(t *testing.T) {
	const doc = `<w:p><w:bookmarkStart w:id="1" w:name="Present"/><w:r><w:t>real source</w:t></w:r><w:bookmarkEnd w:id="1"/></w:p>
<w:p><w:fldSimple w:instr="REF Lost \h"><w:r><w:t>Stored title</w:t></w:r></w:fldSimple></w:p>
<w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> PAGEREF MissingPage \h </w:instrText></w:r>
<w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>12</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>
<w:p><w:fldSimple w:instr="REF present \h"><w:r><w:t>old cache</w:t></w:r></w:fldSimple></w:p>`
	s, filename := withDocument(t, bodyXML(doc))
	before := fileBytes(t, filename)
	view := mustSnapshot(t, s)
	for _, item := range []struct {
		row            int
		bookmark, text string
		page           bool
	}{{1, "Lost", "Stored title", false}, {2, "MissingPage", "12", true}} {
		var target Run
		for _, run := range view.Blocks[item.row].Paragraph.Runs {
			if run.Link != nil && run.Link.Bookmark == item.bookmark {
				target = run
			}
		}
		if target.Text != item.text || target.Editable || target.Link == nil || !target.Link.Field || !target.Link.MissingTarget ||
			target.Link.RefreshNeeded || target.Link.PageReference != item.page {
			t.Fatalf("orphan reference projection: %+v", target)
		}
		_, err := s.Apply(context.Background(), ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
			{Type: "update_reference", TargetID: target.ID, Reference: &ReferenceEdit{Action: "refresh_bookmark_ref"}},
		}}, "human")
		if err == nil {
			t.Fatalf("orphan %q accepted refresh", item.bookmark)
		}
	}
	resolved := view.Blocks[3].Paragraph.Runs[0]
	if resolved.Link == nil || resolved.Link.MissingTarget || !resolved.Link.RefreshNeeded || resolved.Text != "real source" ||
		!bytes.Equal(before, fileBytes(t, filename)) || mustSnapshot(t, s).Revision != view.Revision {
		t.Fatal("orphan projection affected a valid reference or modified the original")
	}
}

func TestRefreshWriterBookmarkReferencePreservesNativeField(t *testing.T) {
	const marker = `<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> REF Source \h </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r>`
	const result = `<w:r><w:rPr><w:i/></w:rPr><w:t>old</w:t></w:r>`
	const end = `<w:r><w:fldChar w:fldCharType="end"/></w:r>`
	const source = `<w:p><w:bookmarkStart w:id="1" w:name="Source"/><w:r><w:t>새 &amp; 값</w:t></w:r><w:bookmarkEnd w:id="1"/></w:p>`
	page := strings.Replace(marker, " REF ", " PAGEREF ", 1) + `<w:r><w:t>7</w:t></w:r>` + end
	xml := bodyXML(source + `<w:p>` + marker + result + end + `</w:p><w:p>` + page + `</w:p>`)
	session, filename := withDocument(t, xml)
	before := fileBytes(t, filename)
	snap := mustSnapshot(t, session)
	ref := snap.Blocks[1].Paragraph.Runs[3]
	pageref := snap.Blocks[2].Paragraph.Runs[3]
	if ref.Editable || ref.Link == nil || !ref.Link.RefreshNeeded || ref.Text != "새 & 값" || ref.Link.Bookmark != "Source" ||
		pageref.Link == nil || !pageref.Link.PageReference || pageref.Link.RefreshNeeded || pageref.Text != "7" {
		t.Fatal("Writer reference links and refresh state were not projected")
	}
	apply := func(id string) (Snapshot, error) {
		return session.Apply(context.Background(), ApplyInput{SessionID: snap.ID, BaseRevision: snap.Revision, Operations: []Operation{
			{Type: "update_reference", TargetID: id, Reference: &ReferenceEdit{Action: "refresh_bookmark_ref"}},
		}}, "human")
	}
	if _, err := apply(pageref.ID); err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("page field was written by text refresh")
	}
	updated, err := apply(ref.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := updated.Blocks[1].Paragraph.Runs[3]
	if got.Link == nil || got.Link.RefreshNeeded || got.Text != "새 & 값" {
		t.Fatal("cached value did not update")
	}
	if want := strings.Replace(xml, `<w:t>old</w:t>`, `<w:t xml:space="preserve">새 &amp; 값</w:t>`, 1); string(session.pkg.document) != want {
		t.Fatal("field refresh touched XML other than the cached result")
	}
	historyRestore(t, session, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo did not restore the exact package")
	}
}
