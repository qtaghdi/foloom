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
		`<w:r><w:fldChar w:fldCharType="begin"/></w:r>`,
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

func TestSplitMixedSectionEndingParagraphPreservesUnselectedRuns(t *testing.T) {
	ctx := context.Background()
	const anchor = "10000001"
	const firstRun = `<w:r><w:rPr><w:b/></w:rPr><w:t xml:space="preserve">Bold </w:t></w:r>`
	const middleRun = `<w:r><w:rPr><w:i/></w:rPr><w:t>Italic tail</w:t></w:r>`
	const lastRun = `<w:r><w:rPr><w:u w:val="single"/></w:rPr><w:t xml:space="preserve"> after</w:t></w:r>`
	const closing = `<w:sectPr><w:pgSz w:w="12240" w:h="15840"/><w:pgNumType w:start="8"/></w:sectPr>`
	const opening = `<w:p xmlns:w14="` + word2010NS + `" w14:paraId="` + anchor + `">`
	const next = `<w:p><w:r><w:t>Following section</w:t></w:r></w:p>`
	const final = `<w:sectPr><w:pgSz w:w="15840" w:h="12240" w:orient="landscape"/></w:sectPr>`
	source := opening + `<w:pPr><w:keepLines/>` + closing + `</w:pPr>` + firstRun + middleRun + lastRun + `</w:p>` + next + final
	s, filename := withDocument(t, bodyXML(source))
	original := fileBytes(t, filename)
	beforePackage := s.pkg
	initial := mustSnapshot(t, s)
	paragraph := initial.Blocks[0].Paragraph
	for _, run := range paragraph.Runs {
		if !run.SplitSectionParagraph || paragraph.StructureEditable {
			t.Fatal("expected each simple run to expose only the targeted split")
		}
	}
	op := Operation{Type: "split_section_paragraph", TargetID: paragraph.Runs[1].ID, ExpectedText: "Italic tail", Text: "Italic "}
	input := ApplyInput{SessionID: initial.ID, BaseRevision: initial.Revision, Operations: []Operation{op}}
	after, err := s.Apply(ctx, input, "ai")
	if err != nil {
		t.Fatal(err)
	}
	left, right := after.Blocks[0].Paragraph, after.Blocks[1].Paragraph
	if left.Anchor != anchor || right.Anchor == "" || right.Anchor == anchor || len(left.Runs) != 2 || len(right.Runs) != 2 ||
		left.Runs[0].Text != "Bold " || !left.Runs[0].Bold ||
		left.Runs[1].Text != "Italic " || !left.Runs[1].Italic ||
		right.Runs[0].Text != "tail" || !right.Runs[0].Italic ||
		right.Runs[1].Text != " after" || !right.Runs[1].Underline ||
		after.Sections[0].EndBlock != 1 || after.Sections[1].StartBlock != 2 {
		t.Fatalf("mixed split edited surrounding runs or section ownership: %#v %#v", left, right)
	}
	root, err := parseXML(s.pkg.document)
	if err != nil {
		t.Fatal(err)
	}
	blocks := root.child("body").children
	leftXML, rightXML := string(s.pkg.document[blocks[0].start:blocks[0].end]), string(s.pkg.document[blocks[1].start:blocks[1].end])
	if !strings.Contains(leftXML, firstRun) || strings.Contains(leftXML, lastRun) || strings.Contains(leftXML, closing) ||
		strings.Contains(rightXML, firstRun) || !strings.Contains(rightXML, lastRun) || !strings.Contains(rightXML, closing) ||
		!strings.Contains(string(s.pkg.document), next+final) {
		t.Fatal("unaffected OOXML was duplicated, moved, or rewritten")
	}
	for _, part := range beforePackage.parts {
		if part.header.Name != "word/document.xml" && !bytes.Equal(part.data, s.pkg.partData(part.header.Name, nil)) {
			t.Fatal("split changed unrelated package part", part.header.Name)
		}
	}
	historyRestore(t, s, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo did not restore source bytes")
	}
}

func TestSplitSectionRejectsInheritedPageBreakAndNumbering(t *testing.T) {
	for _, prop := range []string{`<w:pageBreakBefore/>`, `<w:numPr><w:numId w:val="8"/></w:numPr>`} {
		s, filename := withDocument(t, bodyXML(`<w:p><w:pPr><w:pStyle w:val="TestBoundary"/><w:sectPr/></w:pPr><w:r><w:t>Split here</w:t></w:r></w:p><w:p/>`))
		style := `<w:styles xmlns:w="` + wordNS + `"><w:style w:type="paragraph" w:styleId="TestBoundary"><w:pPr>` + prop + `</w:pPr></w:style></w:styles>`
		rewritePackage(t, filename, func(_ string, raw []byte) []byte { return raw }, map[string][]byte{
			"word/layout-style.xml": []byte(style),
			documentRelationships:   []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="style" Type="` + officeRelNS + `/styles" Target="layout-style.xml"/></Relationships>`),
		})
		var err error
		s, err = Open(context.Background(), filename)
		if err != nil {
			t.Fatal(err)
		}
		initial := mustSnapshot(t, s)
		target := initial.Blocks[0].Paragraph.Runs[0]
		original := fileBytes(t, filename)
		_, err = s.Apply(context.Background(), ApplyInput{SessionID: initial.ID, BaseRevision: initial.Revision, Operations: []Operation{
			{Type: "split_section_paragraph", TargetID: target.ID, ExpectedText: target.Text, Text: "Split "},
		}}, "human")
		if target.SplitSectionParagraph || err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
			t.Fatal("inherited layout bypassed the section split guard", prop)
		}
	}
}
