package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestMergeSectionEndingParagraphsRetainsRunsAndNativeSection(t *testing.T) {
	const a = `<w:r><w:rPr><w:b/></w:rPr><w:t xml:space="preserve">Left </w:t></w:r>`
	const b = `<w:r><w:rPr><w:i/></w:rPr><w:t>Right</w:t></w:r>`
	const c = `<w:r><w:rPr><w:u w:val="single"/></w:rPr><w:t xml:space="preserve"> tail</w:t></w:r>`
	const sec = `<w:sectPr><w:pgSz w:w="12240" w:h="15840"/><w:pgNumType w:start="4"/></w:sectPr>`
	const next = `<w:p><w:r><w:t>Next section</w:t></w:r></w:p><w:sectPr><w:type w:val="nextPage"/></w:sectPr>`
	opening := `<w:p xmlns:w14="` + word2010NS + `" w14:paraId="10000001">`
	inputXML := opening + `<w:pPr><w:keepLines/></w:pPr>` + a + `</w:p>` +
		`<w:p xmlns:w14="` + word2010NS + `" w14:paraId="10000002"><w:pPr><w:keepLines/>` + sec + `</w:pPr>` + b + c + `</w:p>` + next
	s, filename := withDocument(t, bodyXML(inputXML))
	initial := mustSnapshot(t, s)
	first := initial.Blocks[1].Paragraph.Runs[0]
	if !first.MergeSectionParagraph || initial.Blocks[1].Paragraph.Runs[1].MergeSectionParagraph {
		t.Fatal("only the first run should expose the merge")
	}
	before := fileBytes(t, filename)
	input := ApplyInput{SessionID: initial.ID, BaseRevision: initial.Revision, Operations: []Operation{
		{Type: "merge_section_paragraph", TargetID: first.ID, ExpectedText: first.Text},
	}}
	saved, err := s.Apply(context.Background(), input, "ai")
	if err != nil {
		t.Fatal(err)
	}
	want := bodyXML(opening + `<w:pPr><w:keepLines/>` + sec + `</w:pPr>` + a + b + c + `</w:p>` + next)
	if string(s.pkg.document) != want || len(saved.Blocks) != 2 || saved.Blocks[0].Paragraph.Anchor != "10000001" ||
		saved.Sections[0].EndBlock != 0 || saved.Sections[1].StartBlock != 1 {
		t.Fatal("merge altered text, identity, formatting, or section positions")
	}
	historyRestore(t, s, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo did not restore exact bytes")
	}
}

func TestProtectedSectionMergesRefuseDifferentFormattingAndBoundaries(t *testing.T) {
	const text = `<w:r><w:t>Left</w:t></w:r>`
	const right = `<w:p><w:pPr><w:sectPr/></w:pPr><w:r><w:t>Right</w:t></w:r></w:p>`
	for _, left := range []string{
		`<w:p><w:pPr><w:jc w:val="center"/></w:pPr>` + text + `</w:p>`,
		`<w:p><w:pPr><w:sectPr/></w:pPr>` + text + `</w:p>`,
		`<w:p><w:pPr><w:pageBreakBefore/></w:pPr>` + text + `</w:p>`,
		`<w:p><w:bookmarkStart w:id="1" w:name="ref"/>` + text + `<w:bookmarkEnd w:id="1"/></w:p>`,
		`<w:p>` + text + `</w:p><!-- Preserve this location -->`,
	} {
		s, filename := withDocument(t, bodyXML(left+right))
		initial := mustSnapshot(t, s)
		run := initial.Blocks[1].Paragraph.Runs[0]
		before := fileBytes(t, filename)
		_, err := s.Apply(context.Background(), ApplyInput{SessionID: initial.ID, BaseRevision: initial.Revision, Operations: []Operation{
			{Type: "merge_section_paragraph", TargetID: run.ID, ExpectedText: "Right"},
		}}, "human")
		if run.MergeSectionParagraph || err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
			t.Fatal("protected merge accepted", strings.TrimSpace(left))
		}
	}
}
