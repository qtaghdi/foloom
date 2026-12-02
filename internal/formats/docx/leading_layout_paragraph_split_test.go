package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestSplitParagraphAfterLeadingPageBreak(t *testing.T) {
	for _, tc := range []struct {
		name          string
		inheritsBreak bool
	}{
		{"direct", false},
		{"direct with inherited break", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			const originalID = "1000000A"
			const marker = `<w:pageBreakBefore xmlns:w="` + wordNS + `" w:val="true"/>`
			const prefix = `<w:p><w:r><w:t>Before page break</w:t></w:r></w:p>`
			const suffix = `<w:p><w:r><w:t>Following</w:t></w:r></w:p>`
			style := ""
			if tc.inheritsBreak {
				style = `<w:pStyle w:val="PageHeading"/>`
			}
			body := prefix + `<w:p xmlns:w14="` + word2010NS + `" w14:paraId="` + originalID + `"><w:pPr>` + style + marker +
				`<w:jc w:val="center"/></w:pPr><w:r><w:rPr><w:i/></w:rPr><w:t>Leader Tail</w:t></w:r></w:p>` + suffix
			s, filename := withDocument(t, bodyXML(body))
			if tc.inheritsBreak {
				styles := []byte(`<w:styles xmlns:w="` + wordNS + `"><w:style w:type="paragraph" w:styleId="PageHeading"><w:pPr><w:pageBreakBefore/></w:pPr><w:rPr><w:b/></w:rPr></w:style></w:styles>`)
				rewritePackage(t, filename, func(_ string, data []byte) []byte { return data }, map[string][]byte{
					"word/layout-styles.xml": styles,
					documentRelationships:    []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="rIdLayoutStyles" Type="` + officeRelNS + `/styles" Target="layout-styles.xml"/></Relationships>`),
				})
				var err error
				s, err = Open(ctx, filename)
				if err != nil {
					t.Fatal(err)
				}
			}
			before := fileBytes(t, filename)
			original := s.pkg
			initial := mustSnapshot(t, s)
			target := initial.Blocks[1].Paragraph.Runs[0]
			if !target.SplitLayoutParagraph || !initial.Blocks[1].Paragraph.PageBreakBefore || initial.Blocks[1].Paragraph.StructureEditable {
				t.Fatal("leading page break should expose only the targeted split")
			}
			apply := func(operation Operation) (Snapshot, error) {
				return s.Apply(ctx, ApplyInput{SessionID: initial.ID, BaseRevision: initial.Revision, Operations: []Operation{operation}}, "human")
			}
			want := Operation{Type: "split_layout_paragraph", TargetID: target.ID, ExpectedText: target.Text, Text: "Leader "}
			for _, invalid := range []Operation{
				{Type: want.Type, TargetID: initial.Blocks[0].Paragraph.Runs[0].ID, ExpectedText: "Before page break", Text: "Before "},
				{Type: "split_section_paragraph", TargetID: target.ID, ExpectedText: want.ExpectedText, Text: want.Text},
				{Type: want.Type, TargetID: target.ID, ExpectedText: "stale", Text: want.Text},
				{Type: want.Type, TargetID: target.ID, ExpectedText: want.ExpectedText, Text: ""},
			} {
				if _, err := apply(invalid); err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
					t.Fatalf("unsupported split changed file: %+v", invalid)
				}
			}
			saved, err := apply(want)
			if err != nil {
				t.Fatal(err)
			}
			left, right := saved.Blocks[1].Paragraph, saved.Blocks[2].Paragraph
			if left.Anchor != originalID || right.Anchor == "" || right.Anchor == originalID || !left.PageBreakBefore || right.PageBreakBefore ||
				left.Runs[0].Text != "Leader " || right.Runs[0].Text != "Tail" || !left.Runs[0].Italic || !right.Runs[0].Italic ||
				left.Runs[0].Bold != tc.inheritsBreak || left.Runs[0].Bold != right.Runs[0].Bold ||
				left.Layout.Align != "center" || right.Layout.Align != "center" || left.StyleID != right.StyleID ||
				!right.StructureEditable || !strings.Contains(string(s.pkg.document), prefix) || !strings.Contains(string(s.pkg.document), suffix) {
				t.Fatalf("split lost layout, formatting, or identity: %#v %#v", left, right)
			}
			if strings.Count(string(s.pkg.document), marker) != 1 || strings.Contains(string(s.pkg.document), `val="0"`) != tc.inheritsBreak {
				t.Fatal("expected one original marker and an off override only when inherited")
			}
			for _, part := range original.parts {
				if part.header.Name != "word/document.xml" && !bytes.Equal(part.data, s.pkg.partData(part.header.Name, nil)) {
					t.Fatal("split changed unrelated package part", part.header.Name)
				}
			}
			reopened, err := Open(ctx, filename)
			if err != nil {
				t.Fatal(err)
			}
			v := mustSnapshot(t, reopened)
			if !v.Blocks[1].Paragraph.PageBreakBefore || v.Blocks[2].Paragraph.PageBreakBefore {
				t.Fatal("page boundary did not survive reopening")
			}
			historyRestore(t, reopened, "undo")
			if !bytes.Equal(before, fileBytes(t, filename)) {
				t.Fatal("undo changed original package bytes")
			}
		})
	}
}

func TestLeadingPageSplitRefusesCompoundMarkersAndProtectedRuns(t *testing.T) {
	const marker = `<w:pageBreakBefore/>`
	const text = `<w:r><w:t>Leader Tail</w:t></w:r>`
	for name, contents := range map[string]string{
		"duplicate":                `<w:pPr>` + marker + marker + `</w:pPr>` + text,
		"unknown marker attribute": `<w:pPr><w:pageBreakBefore w:unknown="1"/></w:pPr>` + text,
		"run split":                `<w:pPr>` + marker + `</w:pPr>` + text + `<w:r><w:t>Extra</w:t></w:r>`,
		"list":                     `<w:pPr>` + marker + `<w:numPr><w:numId w:val="7"/></w:numPr></w:pPr>` + text,
		"bookmarked":               `<w:pPr>` + marker + `</w:pPr><w:bookmarkStart w:id="1" w:name="anchor"/>` + text + `<w:bookmarkEnd w:id="1"/>`,
		"trailing break":           `<w:pPr>` + marker + `</w:pPr>` + text + `<w:r><w:br w:type="page"/></w:r>`,
		"section":                  `<w:pPr>` + marker + `<w:sectPr/></w:pPr>` + text,
	} {
		t.Run(name, func(t *testing.T) {
			s, filename := withDocument(t, bodyXML(`<w:p>`+contents+`</w:p>`))
			initial := mustSnapshot(t, s)
			run := initial.Blocks[0].Paragraph.Runs[0]
			original := fileBytes(t, filename)
			_, err := s.Apply(context.Background(), ApplyInput{SessionID: initial.ID, BaseRevision: initial.Revision, Operations: []Operation{
				{Type: "split_layout_paragraph", TargetID: run.ID, ExpectedText: run.Text, Text: "Leader "},
			}}, "human")
			if run.SplitLayoutParagraph || err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
				t.Fatal("accepted protected leading break or changed bytes")
			}
		})
	}
}
