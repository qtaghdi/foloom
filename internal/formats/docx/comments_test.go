package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestDOCXCommentStoresNativeRangeAndRestoresPackage(t *testing.T) {
	ctx := context.Background()
	s, filename := withDocument(t, bodyXML(`<w:p><w:r><w:t>comment target</w:t></w:r></w:p><w:p><w:r><w:t>other</w:t></w:r></w:p>`))
	original := fileBytes(t, filename)
	v := mustSnapshot(t, s)
	operations := []Operation{{Type: "add_comment", TargetID: v.Blocks[0].ID, Comment: &CommentEdit{Text: "first\nsecond"}}}
	input := ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: operations}
	next, err := s.Apply(ctx, input, "ai")
	if err != nil || len(next.Comments) != 1 || next.Comments[0].Text != "first\nsecond" || next.Comments[0].ParagraphID != next.Blocks[0].ID || next.Comments[0].Author != "AI" {
		t.Fatalf("comment save: %v %+v", err, next.Comments)
	}
	if next.Blocks[0].Paragraph.StructureEditable || !next.Blocks[0].Paragraph.Runs[0].Editable {
		t.Fatal("range must preserve text editing but protect topology")
	}
	for _, name := range []string{"commentRangeStart", "commentRangeEnd", "commentReference"} {
		if !strings.Contains(string(s.pkg.document), name) {
			t.Fatalf("missing %s", name)
		}
	}
	events, err := s.EventsAfter(ctx, 0)
	if err != nil || len(events) != 1 || events[0].TextOnly {
		t.Fatalf("comment event: %v %+v", err, events)
	}
	if _, err = s.Apply(ctx, input, "ai"); err == nil {
		t.Fatal("stale write succeeded")
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	if after := mustSnapshot(t, reopened); len(after.Comments) != 1 || after.Comments[0].ParagraphID != after.Blocks[0].ID {
		t.Fatal("comment location lost after reopen")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo changed original bytes")
	}
}

func TestDOCXCommentLimitsRangeToSelectedRuns(t *testing.T) {
	ctx := context.Background()
	s, path := withDocument(t, bodyXML(`<w:p><w:r><w:t>outside</w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>inside</w:t></w:r><w:r><w:t>after</w:t></w:r></w:p><w:p><w:r><w:t>other</w:t></w:r></w:p>`))
	original := fileBytes(t, path)
	v := mustSnapshot(t, s)
	runs := v.Blocks[0].Paragraph.Runs
	comment := CommentEdit{Text: "selection", StartRunID: runs[1].ID, EndRunID: v.Blocks[1].Paragraph.Runs[0].ID}
	input := ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
		{Type: "add_comment", TargetID: v.Blocks[1].ID, Comment: &comment},
	}}
	if _, err := s.Apply(ctx, input, "human"); err == nil || !bytes.Equal(original, fileBytes(t, path)) {
		t.Fatal("comment was saved with the wrong starting paragraph")
	}
	input.Operations[0].TargetID = v.Blocks[0].ID
	comment.EndRunID = runs[1].ID
	if _, err := s.Apply(ctx, input, "human"); err != nil {
		t.Fatal(err)
	}
	doc := string(s.pkg.document)
	if !strings.Contains(doc, `dwc:id="0"/><w:r><w:rPr><w:b/></w:rPr><w:t>inside</w:t></w:r><dwc:commentRangeEnd`) {
		t.Fatal("comment markers did not wrap the selected run")
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := mustSnapshot(t, reopened)
	if len(snapshot.Comments) != 1 || snapshot.Comments[0].ParagraphID != snapshot.Blocks[0].ID {
		t.Fatal("selection comment was not located after reopening")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, path)) {
		t.Fatal("undo did not restore the original file")
	}
}

func TestDOCXCommentSplitsUTF16RangeWithoutLosingStyle(t *testing.T) {
	ctx := context.Background()
	s, path := withDocument(t, bodyXML(`<w:p><w:r><w:rPr><w:b/></w:rPr><w:t>앞😀뒤</w:t></w:r><w:r><w:rPr><w:i/></w:rPr><w:t>이어간다</w:t></w:r></w:p>`))
	original := fileBytes(t, path)
	v := mustSnapshot(t, s)
	runs := v.Blocks[0].Paragraph.Runs
	start, end := 2, 2
	comment := CommentEdit{Text: "character range", StartRunID: runs[0].ID, EndRunID: runs[1].ID, StartOffset: &start, EndOffset: &end}
	input := ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
		{Type: "add_comment", TargetID: v.Blocks[0].ID, Comment: &comment},
	}}
	if _, err := s.Apply(ctx, input, "human"); err == nil || !bytes.Equal(original, fileBytes(t, path)) {
		t.Fatal("offset inside a surrogate pair changed the document")
	}
	start = 1
	if _, err := s.Apply(ctx, input, "human"); err != nil {
		t.Fatal(err)
	}
	checkRange := func(want string) {
		t.Helper()
		reopened, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		root, err := parseXML(reopened.pkg.document)
		if err != nil {
			t.Fatal(err)
		}
		doc := root.child("body").child("p")
		var selected strings.Builder
		inRange := false
		for _, child := range doc.children {
			switch {
			case child.is("commentRangeStart"):
				inRange = true
			case child.is("commentRangeEnd"):
				inRange = false
			case child.is("r") && child.child("t") != nil:
				value := textContent(child)
				prop := "b"
				if strings.ContainsAny(value, "이어간다") {
					prop = "i"
				}
				if child.child("rPr").child(prop) == nil {
					t.Fatalf("formatting lost for %q", value)
				}
				if inRange {
					selected.WriteString(value)
				}
			}
		}
		if selected.String() != want || textContent(doc) != "앞😀뒤이어간다" {
			t.Fatalf("incorrect range %q or text %q", selected.String(), textContent(doc))
		}
		historyRestore(t, reopened, "undo")
		if !bytes.Equal(original, fileBytes(t, path)) {
			t.Fatal("undo did not restore the original file")
		}
	}
	checkRange("😀뒤이어")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	v = mustSnapshot(t, s)
	runs = v.Blocks[0].Paragraph.Runs
	input.SessionID, input.BaseRevision, input.Operations[0].TargetID = v.ID, v.Revision, v.Blocks[0].ID
	comment.StartRunID, comment.EndRunID, end = runs[0].ID, runs[0].ID, 3
	if _, err := s.Apply(ctx, input, "human"); err != nil {
		t.Fatal(err)
	}
	checkRange("😀")
}

func TestAddCommentAcrossPlainBodyParagraphs(t *testing.T) {
	ctx := context.Background()
	const a = `<w:p><w:r><w:rPr><w:b/></w:rPr><w:t>Before 😀 first</w:t></w:r></w:p>`
	const b = `<w:p><w:r><w:t>Middle text</w:t></w:r></w:p>`
	const c = `<w:p><w:r><w:rPr><w:i/></w:rPr><w:t>last after</w:t></w:r></w:p>`
	s, filename := withDocument(t, bodyXML(a+b+c))
	original := fileBytes(t, filename)
	view := mustSnapshot(t, s)
	begin, end := 7, 4
	comment := CommentEdit{Text: "Review this range", StartRunID: view.Blocks[0].Paragraph.Runs[0].ID,
		EndRunID: view.Blocks[2].Paragraph.Runs[0].ID, StartOffset: &begin, EndOffset: &end}
	op := Operation{Type: "add_comment", TargetID: view.Blocks[0].ID, Comment: &comment}
	apply := func(ops ...Operation) (Snapshot, error) {
		return s.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: ops}, "human")
	}
	begin = 8 // inside the emoji surrogate pair
	if _, err := apply(op); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("invalid Unicode boundary changed source")
	}
	begin = 7
	if _, err := apply(op, op); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("multi-paragraph comment was accepted in a batch")
	}
	saved, err := apply(op)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Comments) != 1 || saved.Comments[0].ParagraphID != saved.Blocks[0].ID {
		t.Fatal("comment did not link to the start paragraph")
	}
	root, err := parseXML(s.pkg.document)
	if err != nil {
		t.Fatal(err)
	}
	blocks := root.child("body").children
	first, last := blocks[0], blocks[2]
	start, finish := first.child("commentRangeStart"), last.child("commentRangeEnd")
	if start == nil || finish == nil || start.attr("id") != finish.attr("id") ||
		!last.has("commentReference") || string(s.pkg.document[blocks[1].start:blocks[1].end]) != b {
		t.Fatal("comment markers or middle paragraph changed unexpectedly")
	}
	if textContent(first) != "Before 😀 first" || textContent(last) != "last after" || !first.has("b") || !last.has("i") {
		t.Fatal("endpoint text or formatting was lost")
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	if comments := mustSnapshot(t, reopened).Comments; len(comments) != 1 || comments[0].Text != comment.Text {
		t.Fatal("comment did not survive reopen")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo did not restore the exact package")
	}
}

func TestCommentCannotCrossProtectedBlocks(t *testing.T) {
	const a = `<w:p><w:r><w:t>First</w:t></w:r></w:p>`
	const b = `<w:p><w:r><w:t>Last</w:t></w:r></w:p>`
	for name, middle := range map[string]string{
		"table":    `<w:tbl><w:tr><w:tc><w:p><w:r><w:t>Cell</w:t></w:r></w:p></w:tc></w:tr></w:tbl>`,
		"section":  `<w:p><w:pPr><w:sectPr/></w:pPr><w:r><w:t>Section</w:t></w:r></w:p>`,
		"page":     `<w:p><w:pPr><w:pageBreakBefore/></w:pPr><w:r><w:t>Next page</w:t></w:r></w:p>`,
		"field":    `<w:p><w:fldSimple w:instr="PAGE"><w:r><w:t>1</w:t></w:r></w:fldSimple></w:p>`,
		"bookmark": `<w:p><w:bookmarkStart w:id="3" w:name="Protected"/><w:r><w:t>Protected</w:t></w:r><w:bookmarkEnd w:id="3"/></w:p>`,
	} {
		t.Run(name, func(t *testing.T) {
			s, filename := withDocument(t, bodyXML(a+middle+b))
			before := fileBytes(t, filename)
			view := mustSnapshot(t, s)
			_, err := s.Apply(context.Background(), ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
				{Type: "add_comment", TargetID: view.Blocks[0].ID, Comment: &CommentEdit{Text: "Blocked", StartRunID: view.Blocks[0].Paragraph.Runs[0].ID, EndRunID: view.Blocks[2].Paragraph.Runs[0].ID}},
			}}, "human")
			if err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
				t.Fatal("protected comment range modified source")
			}
		})
	}
}
