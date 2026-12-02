package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestSplitSectionEndingParagraphRetainsExactSettings(t *testing.T) {
	ctx := context.Background()
	const closing = `<w:sectPr><w:pgSz w:w="12240" w:h="15840"/><w:pgNumType w:start="8"/><w:cols w:num="2"/></w:sectPr>`
	const following = `<w:sectPr><w:type w:val="nextPage"/><w:pgSz w:w="15840" w:h="12240" w:orient="landscape"/></w:sectPr>`
	const source = `<w:p xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml" w14:paraId="10000001"><w:pPr><w:keepLines/>` + closing + `</w:pPr><w:r><w:rPr><w:b/></w:rPr><w:t>처음 끝</w:t></w:r></w:p>`
	s, filename := withDocument(t, bodyXML(source+`<w:p><w:r><w:t>following section</w:t></w:r></w:p>`+following))
	original := fileBytes(t, filename)
	first := mustSnapshot(t, s)
	body := first.Blocks[0].Paragraph
	if !body.Runs[0].SplitSectionParagraph || body.StructureEditable {
		t.Fatal("one supported text run at the section boundary should expose a split")
	}
	op := Operation{Type: "split_section_paragraph", TargetID: body.Runs[0].ID, ExpectedText: "처음 끝", Text: "처음 "}
	apply := func(op Operation) (Snapshot, error) {
		return s.Apply(ctx, ApplyInput{SessionID: first.ID, BaseRevision: first.Revision, Operations: []Operation{op}}, "ai")
	}
	invalid := op
	invalid.ExpectedText = "오래된 값"
	if _, err := apply(invalid); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("mismatched text changed the original")
	}
	after, err := apply(op)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Sections) != 2 || after.Sections[0].EndBlock != 1 || after.Sections[1].StartBlock != 2 ||
		after.Sections[0].Page != first.Sections[0].Page || after.Sections[1].Page != first.Sections[1].Page ||
		after.Sections[0].PageNumberStart == nil || *after.Sections[0].PageNumberStart != 8 ||
		bytes.Count(s.pkg.document, []byte(closing)) != 1 || !bytes.Contains(s.pkg.document, []byte(following)) {
		t.Fatalf("section settings or ownership changed: %+v", after.Sections)
	}
	for i, text := range []string{"처음 ", "끝", "following section"} {
		p := after.Blocks[i].Paragraph
		if p.Runs[0].Text != text || i < 2 && !p.Runs[0].Bold {
			t.Fatalf("split changed text or format: %+v", p)
		}
	}
	if after.Blocks[0].Paragraph.Anchor != first.Blocks[0].Paragraph.Anchor ||
		after.Blocks[1].Paragraph.Anchor == "" || after.Blocks[0].Paragraph.Anchor == after.Blocks[1].Paragraph.Anchor ||
		strings.Count(string(s.pkg.document), "<w:keepLines/>") != 2 {
		t.Fatal("split did not retain the original identity and inherit formatting")
	}
	reopened, err := Open(ctx, filename)
	if err != nil || mustSnapshot(t, reopened).Sections[0].EndBlock != 1 {
		t.Fatalf("could not reopen the new section boundary: %v", err)
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo did not restore exact source bytes")
	}
}

func TestSplitSectionEndingParagraphProtectsComplexRuns(t *testing.T) {
	for _, extra := range []string{
		`<w:r><w:t>other run</w:t></w:r>`,
		`<w:bookmarkStart w:id="1" w:name="section"/><w:bookmarkEnd w:id="1"/>`,
		`<w:r><w:br w:type="page"/></w:r>`,
	} {
		s, filename := withDocument(t, bodyXML(`<w:p><w:pPr><w:sectPr/></w:pPr><w:r><w:t>existing text</w:t></w:r>`+extra+`</w:p><w:p/><w:sectPr/>`))
		initial := mustSnapshot(t, s)
		run := initial.Blocks[0].Paragraph.Runs[0]
		original := fileBytes(t, filename)
		_, err := s.Apply(context.Background(), ApplyInput{
			SessionID: initial.ID, BaseRevision: initial.Revision,
			Operations: []Operation{{Type: "split_section_paragraph", TargetID: run.ID, ExpectedText: "existing text", Text: "existing "}},
		}, "human")
		if run.SplitSectionParagraph || err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
			t.Fatalf("unsupported split changed the file, extra XML %s", extra)
		}
	}
}
