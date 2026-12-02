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

func TestMergeEmptySectionParagraphKeepsPreviousProperties(t *testing.T) {
	const format = `<w:pPr><w:pStyle w:val="Normal"/><w:jc w:val="center"/><w:rPr/></w:pPr>`
	const leftOpen = `<w:p xmlns:w14="` + word2010NS + `" w14:paraId="12345678">`
	const leftText = `<w:r><w:rPr><w:b/></w:rPr><w:t>Section content</w:t></w:r>`
	const left = leftOpen + format + leftText + `</w:p>`
	const closing = `<w:sectPr xmlns:r="` + officeRelNS + `"><w:headerReference w:type="default" r:id="Header"/><w:pgSz w:w="12240" w:h="15840"/><w:cols w:num="2" w:sep="1"/></w:sectPr>`
	const right = `<w:p xmlns:w14="` + word2010NS + `"><w:pPr>` + closing + `</w:pPr></w:p>`
	const next = `<w:p><w:r><w:t>Next section</w:t></w:r></w:p><w:sectPr><w:type w:val="nextPage"/><w:pgSz w:w="15840" w:h="12240" w:orient="landscape"/></w:sectPr>`
	ctx := context.Background()
	s, filename := withDocument(t, bodyXML(left+right+next))
	original := fileBytes(t, filename)
	before := mustSnapshot(t, s)
	empty := before.Blocks[1].Paragraph.Runs[0]
	if !empty.MergeSectionParagraph || empty.SplitSectionParagraph || empty.Text != "" {
		t.Fatalf("empty boundary did not expose only the merge capability: %+v", empty)
	}
	in := ApplyInput{SessionID: before.ID, BaseRevision: before.Revision, Operations: []Operation{
		{Type: "merge_section_paragraph", TargetID: empty.ID},
	}}
	saved, err := s.Apply(ctx, in, "ai")
	if err != nil {
		t.Fatal(err)
	}
	want := bodyXML(leftOpen + strings.Replace(format, "</w:pPr>", closing+"</w:pPr>", 1) + leftText + "</w:p>" + next)
	if string(s.pkg.document) != want || saved.Blocks[0].Paragraph.Anchor != "12345678" ||
		len(saved.Sections) != 2 || saved.Sections[0].EndBlock != 0 || saved.Sections[1].StartBlock != 1 {
		t.Fatal("deleting the empty placeholder changed surviving content or section settings")
	}
	historyRestore(t, s, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo changed the source package")
	}

	for name, raw := range map[string]string{
		"own paragraph property": left + strings.Replace(right, "<w:pPr>", "<w:pPr><w:keepLines/>", 1) + next,
		"range through both": `<w:p><w:bookmarkStart w:id="100" w:name="Protection"/></w:p>` + left + right +
			`<w:p><w:bookmarkEnd w:id="100"/></w:p>` + next,
		"tracked section": left + strings.Replace(right, "</w:sectPr>", `<w:sectPrChange w:id="5"/></w:sectPr>`, 1) + next,
	} {
		t.Run(name, func(t *testing.T) {
			s, filename := withDocument(t, bodyXML(raw))
			before := mustSnapshot(t, s)
			id := ""
			for _, block := range before.Blocks {
				if p := block.Paragraph; p != nil {
					for _, run := range p.Runs {
						if run.MergeSectionParagraph {
							t.Fatal("protected empty boundary exposed merge")
						}
						if run.Editable && run.Text == "" {
							id = run.ID
						}
					}
				}
			}
			if id == "" {
				t.Fatal("missing virtual empty run")
			}
			original := fileBytes(t, filename)
			if _, err := s.Apply(ctx, ApplyInput{SessionID: before.ID, BaseRevision: before.Revision, Operations: []Operation{
				{Type: "merge_section_paragraph", TargetID: id},
			}}, "ai"); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
				t.Fatal("protected boundary was modified")
			}
		})
	}
}
