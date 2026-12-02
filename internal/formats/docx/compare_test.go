package docx

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCompareCreatesReviewCopyAndReportsUnmatchedBlocks(t *testing.T) {
	ctx := context.Background()
	p := func(text string) string { return "<w:p><w:r><w:t>" + text + "</w:t></w:r></w:p>" }
	_, originalPath := withDocument(t, bodyXML(p("Title")+p("old")+p("Anchor")+p("removed block")+p("Final")))
	_, revisedPath := withDocument(t, bodyXML(p("Title")+p("new")+p("Anchor")+p("Final")))
	original, revised := fileBytes(t, originalPath), fileBytes(t, revisedPath)
	review, report, err := Compare(ctx, original, revised)
	if err != nil {
		t.Fatal(err)
	}
	if report.Changed != 1 || len(report.Skipped) != 1 || report.Skipped[0].Reason != "ambiguous" ||
		report.Skipped[0].Original == nil || report.Skipped[0].Original.Start != 4 || report.Skipped[0].Revised != nil {
		t.Fatalf("unexpected comparison report %+v", report)
	}
	originalPkg, err := loadPackage(original)
	if err != nil {
		t.Fatal(err)
	}
	reviewPath := filepath.Join(t.TempDir(), "review.docx")
	if err := os.WriteFile(reviewPath, review, 0600); err != nil {
		t.Fatal(err)
	}
	session, err := Open(ctx, reviewPath)
	if err != nil {
		t.Fatal(err)
	}
	reviewParts := map[string][]byte{}
	for _, part := range session.pkg.parts {
		reviewParts[part.header.Name] = part.data
	}
	for _, part := range originalPkg.parts {
		if part.header.Name != "word/document.xml" && !bytes.Equal(part.data, reviewParts[part.header.Name]) {
			t.Fatalf("comparison modified unrelated part %s", part.header.Name)
		}
	}
	if !bytes.Equal(original, fileBytes(t, originalPath)) || !bytes.Equal(revised, fileBytes(t, revisedPath)) {
		t.Fatal("comparison modified an input file")
	}
	snapshot := mustSnapshot(t, session)
	runs := snapshot.Blocks[1].Paragraph.Runs
	if !snapshot.TrackedChanges || len(runs) != 2 || runs[0].Object == nil || runs[1].Object == nil ||
		runs[0].Object.Kind != "tracked_delete" || runs[0].Object.Text != "old" ||
		runs[1].Object.Kind != "tracked_insert" || runs[1].Object.Text != "new" {
		t.Fatalf("comparison lost native revisions %+v", runs)
	}
	snapshot, err = session.Apply(ctx, ApplyInput{SessionID: snapshot.ID, BaseRevision: snapshot.Revision, Operations: []Operation{
		{Type: "accept_revision", TargetID: runs[0].ID},
		{Type: "accept_revision", TargetID: runs[1].ID},
	}}, "human")
	if err != nil || textContentForTest(*snapshot.Blocks[1].Paragraph) != "new" {
		t.Fatalf("accepting comparison revisions failed %v", err)
	}
}

func TestCompareUsesSafeParagraphIdentityAndRetainsAmbiguity(t *testing.T) {
	type sample struct {
		name, original, revised string
		changed, skipped        int
	}
	p := func(text string) string { return "<w:p><w:r><w:t>" + text + "</w:t></w:r></w:p>" }
	id := func(value, text string) string {
		return `<w:p xmlns:w14="` + word2010NS + `" w14:paraId="` + value + `"><w:r><w:t>` + text + "</w:t></w:r></w:p>"
	}
	for _, s := range []sample{
		{"stable IDs", id("00000001", "old") + id("00000002", "previous"), id("00000001", "new") + id("00000002", "current"), 2, 0},
		{"blank revised run", p("old"), "<w:p/>", 1, 0},
		{"identical duplicate", p("same") + p("same"), p("same") + p("same"), 0, 0},
		{"uncertain repeated paragraph", p("same") + p("same"), p("same") + p("new"), 0, 1},
		{"crossing anchors", p("original") + p("revised"), p("revised") + p("original"), 0, 1},
		{"opaque body change", `<w:p><w:r><w:t>first</w:t></w:r><w:r><w:t>second</w:t></w:r></w:p>`, p("new"), 0, 1},
		{"duplicate ID across revised story", id("00000001", "old") + p("context"), id("00000001", "duplicate") + id("00000001", "ambiguous") + p("context"), 0, 1},
	} {
		t.Run(s.name, func(t *testing.T) {
			_, originalPath := withDocument(t, bodyXML(s.original))
			_, revisedPath := withDocument(t, bodyXML(s.revised))
			before, after := fileBytes(t, originalPath), fileBytes(t, revisedPath)
			content, report, err := Compare(context.Background(), before, after)
			if err != nil || report.Changed != s.changed || len(report.Skipped) != s.skipped {
				t.Fatalf("changed %d skipped %v error %v", report.Changed, report.Skipped, err)
			}
			if s.changed == 0 && !bytes.Equal(before, content) {
				t.Fatal("no-op comparison repacked original")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := Compare(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
