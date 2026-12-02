package docx

import (
	"bytes"
	"context"
	"testing"
)

func TestFollowingParagraphStyleUsesNativeDefaultsOnASeparateParagraph(t *testing.T) {
	const headingProps = `<w:pPr><w:pStyle w:val="Heading"/><w:keepNext/><w:spacing w:before="480" w:after="0"/></w:pPr>`
	const lastRun = `<w:r><w:rPr><w:rStyle w:val="Accent"/><w:rFonts w:asciiTheme="majorHAnsi" w:hAnsiTheme="majorHAnsi" w:eastAsia="Noto Serif CJK KR" w:cs="Arabic Typesetting"/><w:i/><w:lang w:val="en-GB" w:eastAsia="ja-JP" w:bidi="ar-SA"/></w:rPr><w:t>Project 한글</w:t></w:r>`
	_, path := withDocument(t, bodyXML(`<w:p>`+headingProps+lastRun+`</w:p>`))
	styles := []byte(`<w:styles xmlns:w="` + wordNS + `">
<w:style w:type="character" w:styleId="Accent"><w:rPr><w:color w:val="AA3322"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="Heading"><w:next w:val="Body"/><w:pPr><w:outlineLvl w:val="0"/></w:pPr><w:rPr><w:b/><w:sz w:val="28"/><w:lang w:val="en-GB" w:eastAsia="ja-JP"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="Body"><w:basedOn w:val="BodyBase"/></w:style>
<w:style w:type="paragraph" w:styleId="BodyBase"><w:pPr><w:jc w:val="center"/></w:pPr><w:rPr><w:sz w:val="24"/><w:lang w:val="en-US" w:eastAsia="ko-KR"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="List"><w:pPr><w:numPr/></w:pPr></w:style>
<w:style w:type="paragraph" w:styleId="UnsupportedNext"><w:next w:val="List"/></w:style>
</w:styles>`)
	rels := []byte(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="styles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`)
	rewritePackage(t, path, func(_ string, data []byte) []byte { return data }, map[string][]byte{
		"word/styles.xml": styles, "word/_rels/document.xml.rels": rels,
	})
	ctx := context.Background()
	session, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	original := fileBytes(t, path)
	initial := mustSnapshot(t, session)
	paragraph := initial.Blocks[0].Paragraph
	if paragraph.Runs[0].ParagraphStyleOnly || !paragraph.Runs[0].Italic || paragraph.Runs[0].CharacterStyleID != "Accent" {
		t.Fatal("heading fixture did not use direct and character styles")
	}
	for _, style := range initial.Styles {
		switch style.ID {
		case "Heading":
			following := style.Following
			if following == nil || following.ID != "Body" || following.Layout.Align != "center" ||
				following.OutlineLevel != nil || following.Run.Bold || following.Run.SizeHalfPoints != 24 {
				t.Fatalf("following paragraph did not project the destination inheritance: %+v", following)
			}
		default:
			if style.Following != nil {
				t.Fatal("unexpected following paragraph", style.ID)
			}
		}
	}
	styleID := "Body"
	run := RunContent{SourceID: paragraph.Runs[0].ID, Text: "Body 본문", UseParagraphDefaults: true, Style: &InlineStyle{ProofingLang: "de-DE"}}
	next := ParagraphContent{
		SourceID: paragraph.ID, StyleDefaults: true,
		Format: &ParagraphFormat{StyleID: &styleID}, Runs: []RunContent{run},
	}
	left := ParagraphContent{SourceID: paragraph.ID, Runs: []RunContent{{SourceID: run.SourceID, Text: paragraph.Runs[0].Text}}}
	invalid := paragraphPlan(initial, left, next)
	if _, err := session.Apply(ctx, invalid, "human"); err == nil {
		t.Fatal("style defaults were accepted without a new paragraph identity")
	}
	if !bytes.Equal(original, fileBytes(t, path)) || mustSnapshot(t, session).Revision != initial.Revision {
		t.Fatal("refusal changed bytes or revision")
	}
	next.NewIdentity = true
	snapshot, err := session.Apply(ctx, paragraphPlan(initial, left, next), "human")
	if err != nil {
		t.Fatal(err)
	}
	leftAfter, right := snapshot.Blocks[0].Paragraph, snapshot.Blocks[1].Paragraph
	if leftAfter.StyleID != "Heading" || leftAfter.OutlineLevel == nil || !leftAfter.Runs[0].Bold ||
		right.StyleID != "Body" || right.OutlineLevel != nil || right.Layout.Align != "center" ||
		right.Runs[0].SizeHalfPoints != 24 || right.Runs[0].Bold || right.Runs[0].Italic ||
		right.Runs[0].CharacterStyleID != "" || right.Runs[0].Text != run.Text ||
		right.Runs[0].ProofingLang != "de-DE" || right.Runs[0].EastAsiaLang != "ko-KR" {
		t.Fatalf("new paragraph did not use its native style: left=%+v right=%+v", leftAfter, right)
	}
	if bytes.Count(session.pkg.document, []byte(lastRun[len("<w:r>"):])) != 1 || bytes.Count(session.pkg.document, []byte(`w:bidi="ar-SA"`)) != 1 ||
		bytes.Count(session.pkg.document, []byte(`w:before="480"`)) != 1 ||
		bytes.Count(session.pkg.document, []byte(`<w:keepNext/>`)) != 1 ||
		!bytes.Equal(styles, session.pkg.partData("word/styles.xml", nil)) {
		t.Fatal("heading direct properties or style definitions were copied or changed")
	}
	historyRestore(t, session, "undo")
	if !bytes.Equal(original, fileBytes(t, path)) {
		t.Fatal("undo did not restore the exact package")
	}
}
