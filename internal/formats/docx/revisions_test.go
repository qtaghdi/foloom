package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestDOCXReviewsIndividualTrackedTextWithoutChangingOtherRevisions(t *testing.T) {
	insert := `<w:ins w:id="1" w:author="Reviewer" xmlns:cx="urn:run-style"><w:r><w:rPr><w:b/><cx:option/></w:rPr><w:t>inserted</w:t></w:r></w:ins>`
	deleted := `<w:del w:id="2" w:author="Reviewer"><w:r><w:rPr><w:i/></w:rPr><w:delText xml:space="preserve"> deleted &amp; safe </w:delText></w:r></w:del>`
	for _, tc := range []struct {
		name, operation string
		index           int
		kept            string
		untouched       string
	}{
		{"accept insert", "accept_revision", 1, "inserted", deleted},
		{"reject insert", "reject_revision", 1, "", deleted},
		{"accept delete", "accept_revision", 2, "", insert},
		{"reject delete", "reject_revision", 2, " deleted & safe ", insert},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			s, filename := withDocument(t, bodyXML(`<w:p><w:r><w:t>original</w:t></w:r>`+insert+deleted+`</w:p>`))
			before := fileBytes(t, filename)
			v := mustSnapshot(t, s)
			runs := v.Blocks[0].Paragraph.Runs
			selected := runs[tc.index]
			if !v.TrackedChanges || selected.Object == nil || !selected.Object.Editable || selected.Object.Author != "Reviewer" {
				t.Fatal("tracked change not exposed for review")
			}
			if _, err := s.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
				{Type: tc.operation, TargetID: selected.ID},
			}}, "human"); err != nil {
				t.Fatal(err)
			}
			reopened, err := Open(ctx, filename)
			if err != nil {
				t.Fatal(err)
			}
			doc := string(reopened.pkg.document)
			if !strings.Contains(doc, tc.untouched) {
				t.Fatal("review changed another revision")
			}
			var plain []string
			for _, run := range mustSnapshot(t, reopened).Blocks[0].Paragraph.Runs {
				if run.Object == nil {
					plain = append(plain, run.Text)
					if run.Text == "inserted" && (!run.Bold || !strings.Contains(doc, `xmlns:cx="urn:run-style"`)) || run.Text == " deleted & safe " && !run.Italic {
						t.Fatal("review lost text formatting or inherited namespace")
					}
				}
			}
			if strings.Join(plain, "") != "original"+tc.kept {
				t.Fatalf("incorrect reviewed text: %v", plain)
			}
			historyRestore(t, reopened, "undo")
			if !bytes.Equal(before, fileBytes(t, filename)) {
				t.Fatal("undo did not restore original revision XML")
			}
		})
	}
}

func TestDOCXReviewProtectsComplexTrackedRuns(t *testing.T) {
	ctx := context.Background()
	s, filename := withDocument(t, bodyXML(`<w:p><w:del w:id="1"><w:r><w:delText>outer</w:delText></w:r><w:ins w:id="2"><w:r><w:t>nested</w:t></w:r></w:ins></w:del></w:p>`))
	before := fileBytes(t, filename)
	v := mustSnapshot(t, s)
	if _, err := s.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
		{Type: "accept_revision", TargetID: v.Blocks[0].Paragraph.Runs[0].ID},
	}}, "human"); err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("nested tracked content could be silently removed")
	}
}

func TestDOCXTrackedRunPersistsAsNativeInsertAndDelete(t *testing.T) {
	ctx := context.Background()
	raw := `<w:p><w:r><w:rPr><w:b/></w:rPr><w:t>팀 🙂</w:t></w:r><w:r><w:t> suffix</w:t></w:r></w:p>` +
		`<w:p><w:ins w:id="0" w:author="Reviewer"><w:r><w:t>existing</w:t></w:r></w:ins></w:p>`
	s, filename := withDocument(t, bodyXML(raw))
	before := fileBytes(t, filename)
	v := mustSnapshot(t, s)
	run := v.Blocks[0].Paragraph.Runs[0]
	if !run.Trackable {
		t.Fatal("plain formatted run cannot be selected")
	}
	op := Operation{Type: "track_run_text", TargetID: run.ID, ExpectedText: "stale", Text: "연구팀 & 협력"}
	input := ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{op}}
	if _, err := s.Apply(ctx, input, "ai"); err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("stale tracked text committed")
	}
	input.Operations[0].ExpectedText = run.Text
	if _, err := s.Apply(ctx, input, "ai"); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	view := mustSnapshot(t, reopened)
	runs := view.Blocks[0].Paragraph.Runs
	if !view.TrackedChanges || len(runs) != 3 || runs[0].Object == nil || runs[1].Object == nil ||
		runs[0].Object.Kind != "tracked_delete" || runs[0].Object.Text != run.Text ||
		runs[1].Object.Kind != "tracked_insert" || runs[1].Object.Text != op.Text ||
		runs[0].Object.Author != "AI" || runs[0].Object.Date == "" || runs[2].Text != " suffix" {
		t.Fatalf("tracked replacement after reopen: %+v", runs)
	}
	doc := string(reopened.pkg.document)
	if !strings.Contains(doc, `dwr:id="1"`) || !strings.Contains(doc, `dwr:id="2"`) ||
		!strings.Contains(doc, `<w:ins w:id="0" w:author="Reviewer">`) {
		t.Fatal("the new annotation IDs collide with existing revisions")
	}
	accepted, err := reopened.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
		{Type: "accept_revision", TargetID: runs[0].ID}, {Type: "accept_revision", TargetID: runs[1].ID},
	}}, "human")
	if err != nil || accepted.Blocks[0].Paragraph.Runs[0].Text != op.Text || !accepted.Blocks[0].Paragraph.Runs[0].Bold {
		t.Fatalf("accept changed the inserted text or its formatting: %v", err)
	}
	historyRestore(t, reopened, "undo")
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo did not restore original package bytes")
	}
}

func TestDOCXShowsReadOnlyNativeTrackedContentAndKeepsItsPackage(t *testing.T) {
	const complex = `<w:del w:id="1" w:author="Writer" w:date="2026-11-20T09:00:00Z"><w:r><w:delText>Before</w:delText><w:tab/><w:delText>After</w:delText></w:r><w:ins w:id="9"><w:r><w:t>Nested insert</w:t></w:r></w:ins></w:del>`
	const moveStart = `<w:moveFromRangeStart w:id="4" w:name="moved" w:author="Office"/><w:moveFrom w:id="2" w:author="Office" xmlns:u="` + revisionDateUTCNamespace + `" u:dateUtc="2026-11-20T10:20:30Z"><w:r><w:delText>Moved text</w:delText></w:r></w:moveFrom><w:moveFromRangeEnd w:id="4"/>`
	const moveEnd = `<w:moveToRangeStart w:id="5" w:name="moved" w:author="Office"/><w:moveTo w:id="3" w:author="Office" w:date="2026-11-20T23:20:00+09:00"><w:r><w:t>Moved text</w:t></w:r></w:moveTo><w:moveToRangeEnd w:id="5"/>`
	const rangeText = `<w:ins w:id="6" w:author="Office"><w:r><w:t>Within bookmark</w:t></w:r></w:ins>`
	const cellText = `<w:ins w:id="7" w:author="Writer"><w:r><w:t>Cell insert</w:t></w:r></w:ins>`
	const unprotected = `<w:ins w:id="8" w:author="Writer"><w:r><w:t>Unrelated insert</w:t></w:r></w:ins>`
	s, filename := withDocument(t, bodyXML("<w:p>"+complex+"</w:p><w:p>"+moveStart+"</w:p><w:p>"+moveEnd+"</w:p>"+
		`<w:p><w:bookmarkStart w:id="100" w:name="kept"/><w:r><w:t>Start</w:t></w:r></w:p><w:p>`+rangeText+
		`</w:p><w:p><w:r><w:t>End</w:t></w:r><w:bookmarkEnd w:id="100"/></w:p>`+
		"<w:tbl><w:tr><w:tc><w:p>"+cellText+"</w:p></w:tc></w:tr></w:tbl><w:p>"+unprotected+"</w:p>"))
	ctx := context.Background()
	before := fileBytes(t, filename)
	view := mustSnapshot(t, s)
	if !view.TrackedChanges {
		t.Fatal("native review is missing")
	}
	for _, tc := range []struct {
		paragraph                *Paragraph
		kind, reason, text, date string
	}{
		{view.Blocks[0].Paragraph, "tracked_delete", "unsupported_structure", "Before\tAfter", "2026-11-20T09:00:00Z"},
		{view.Blocks[1].Paragraph, "tracked_move_from", "linked_move", "Moved text", "2026-11-20T10:20:30Z"},
		{view.Blocks[2].Paragraph, "tracked_move_to", "linked_move", "Moved text", "2026-11-20T14:20:00Z"},
		{view.Blocks[4].Paragraph, "tracked_insert", "protected_context", "Within bookmark", ""},
		{&view.Blocks[6].Rows[0].Cells[0].Paragraphs[0], "tracked_insert", "protected_context", "Cell insert", ""},
	} {
		var protectedRun Run
		for _, run := range tc.paragraph.Runs {
			if run.Object != nil && run.Object.Kind == tc.kind {
				protectedRun = run
			}
		}
		object := protectedRun.Object
		if object == nil || object.Editable || object.RevisionReadOnly != tc.reason ||
			object.Text != tc.text || object.Date != tc.date || object.Author == "" {
			t.Fatalf("incorrect protected change projection for %q: %+v", tc.text, object)
		}
		for _, kind := range []string{"accept_revision", "reject_revision"} {
			_, err := s.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision,
				Operations: []Operation{{Type: kind, TargetID: protectedRun.ID}}}, "ai")
			if err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
				t.Fatalf("protected native revision was modified: %v", err)
			}
		}
	}
	allowed := view.Blocks[7].Paragraph.Runs[0]
	if !allowed.Object.Editable || allowed.Object.RevisionReadOnly != "" {
		t.Fatalf("unrelated simple revision was protected: %+v", allowed)
	}
	if _, err := s.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision,
		Operations: []Operation{{Type: "accept_revision", TargetID: allowed.ID}}}, "human"); err != nil {
		t.Fatal(err)
	}
	for _, markup := range []string{complex, moveStart, moveEnd, rangeText, cellText} {
		if !bytes.Contains(s.pkg.document, []byte(markup)) {
			t.Fatal("review changed a protected revision payload")
		}
	}
	historyRestore(t, s, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo failed to restore exact native source")
	}
}
