package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestSplitParagraphBeforeTrailingLayoutBreak(t *testing.T) {
	for _, kind := range []string{"page", "column"} {
		t.Run(kind, func(t *testing.T) {
			const anchor = "10000001"
			marker := `<w:r><w:rPr><w:b/></w:rPr><w:br w:type="` + kind + `"/></w:r>`
			body := `<w:p xmlns:w14="` + word2010NS + `" w14:paraId="` + anchor + `"><w:pPr><w:jc w:val="center"/></w:pPr>` +
				`<w:r><w:rPr><w:i/></w:rPr><w:t>First Second</w:t></w:r>` + marker + `</w:p>` +
				`<w:p><w:r><w:t>Following</w:t></w:r></w:p><w:sectPr><w:cols w:num="2"/></w:sectPr>`
			s, filename := withDocument(t, bodyXML(body))
			initial := mustSnapshot(t, s)
			target := initial.Blocks[0].Paragraph.Runs[0]
			if !target.SplitLayoutParagraph || initial.Blocks[0].Paragraph.StructureEditable {
				t.Fatal("expected narrowly editable trailing boundary")
			}
			before := fileBytes(t, filename)
			op := Operation{Type: "split_layout_paragraph", TargetID: target.ID, ExpectedText: target.Text, Text: "First "}
			saved, err := s.Apply(context.Background(), ApplyInput{SessionID: initial.ID, BaseRevision: initial.Revision, Operations: []Operation{op}}, "human")
			if err != nil {
				t.Fatal(err)
			}
			left, right := saved.Blocks[0].Paragraph, saved.Blocks[1].Paragraph
			if left.Anchor != anchor || right.Anchor == "" || right.Anchor == anchor ||
				left.PageBreakAfter || left.ColumnBreakAfter || right.PageBreakAfter != (kind == "page") ||
				right.ColumnBreakAfter != (kind == "column") || left.Runs[0].Text != "First " ||
				right.Runs[0].Text != "Second" || !left.Runs[0].Italic || !right.Runs[0].Italic {
				t.Fatalf("split did not preserve text, layout, or distinct anchors: %#v %#v", left, right)
			}
			if strings.Count(string(s.pkg.document), marker) != 1 || saved.Blocks[2].Paragraph.Runs[0].Text != "Following" {
				t.Fatal("original break or following paragraph changed")
			}
			if _, err = s.RestoreHistory(context.Background(), HistoryInput{SessionID: saved.ID, BaseRevision: saved.Revision, Direction: "undo"}, "human"); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, fileBytes(t, filename)) {
				t.Fatal("undo changed original package bytes")
			}
		})
	}
}

func TestSplitLayoutParagraphProtectsMixedRunsAndReferencedContent(t *testing.T) {
	const text = `<w:r><w:t>First Second</w:t></w:r>`
	const marker = `<w:r><w:br w:type="page"/></w:r>`
	for name, body := range map[string]string{
		"multiple text runs":            text + `<w:r><w:t>Extra</w:t></w:r>` + marker,
		"marker with secondary element": text + `<w:r><w:tab/><w:br w:type="page"/></w:r>`,
		"bookmark":                      `<w:bookmarkStart w:id="1" w:name="ref"/>` + text + `<w:bookmarkEnd w:id="1"/>` + marker,
		"compatibility comment":         text + marker + `<!-- Keep me -->`,
	} {
		t.Run(name, func(t *testing.T) {
			s, filename := withDocument(t, bodyXML(`<w:p>`+body+`</w:p>`))
			initial := mustSnapshot(t, s)
			target := initial.Blocks[0].Paragraph.Runs[0]
			before := fileBytes(t, filename)
			op := Operation{Type: "split_layout_paragraph", TargetID: target.ID, ExpectedText: target.Text, Text: "First "}
			_, err := s.Apply(context.Background(), ApplyInput{SessionID: initial.ID, BaseRevision: initial.Revision, Operations: []Operation{op}}, "human")
			if target.SplitLayoutParagraph || err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
				t.Fatal("accepted protected layout paragraph split or changed bytes")
			}
		})
	}
}
