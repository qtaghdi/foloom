package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestStyleDefinitionsAndSelectionApplyShareOneBatch(t *testing.T) {
	s, path := createTest(t)
	original := fileBytes(t, path)
	v := mustSnapshot(t, s)
	p := v.Blocks[0].Paragraph
	yes := true
	size := 32
	base, heading, accent := "Body", "Heading", "Accent"
	plan := paragraphPlan(Snapshot{ID: v.ID, Revision: v.Revision, Blocks: v.Blocks[:1]}, ParagraphContent{SourceID: p.ID, Format: &ParagraphFormat{StyleID: &heading}, Runs: []RunContent{{SourceID: p.Runs[0].ID, Text: "styled", Style: &InlineStyle{StyleID: &accent}}}})
	plan.Operations = append([]Operation{
		{Type: "define_style", StyleDefinition: &StyleDefinition{ID: base, Name: "본문", Kind: "paragraph", Run: &InlineStyle{Bold: &yes, Font: "한글 Font"}}},
		{Type: "define_style", StyleDefinition: &StyleDefinition{ID: heading, Name: "제목", Kind: "paragraph", BasedOn: &base, Run: &InlineStyle{SizeHalfPoints: &size}, Paragraph: &ParagraphFormat{Align: "center"}}},
		{Type: "define_style", StyleDefinition: &StyleDefinition{ID: accent, Name: "강조", Kind: "character", Run: &InlineStyle{Underline: &yes, Color: "#123456"}}},
	}, plan.Operations...)
	v, err := s.Apply(context.Background(), plan, "human")
	if err != nil {
		t.Fatal(err)
	}
	r := v.Blocks[0].Paragraph.Runs[0]
	if v.Revision != 2 || len(v.Styles) != 3 || v.Blocks[0].Paragraph.StyleID != heading || r.CharacterStyleID != accent || !r.Bold || !r.Underline || r.SizeHalfPoints != 32 || r.Font != "한글 Font" || r.Color != "#123456" {
		t.Fatalf("style application mismatch %+v %+v", v.Styles, r)
	}
	if v.Blocks[0].Paragraph.Layout.Align != "center" {
		t.Fatal("paragraph style not inherited")
	}
	if s.pkg.stylesPath != "word/styles.xml" {
		t.Fatal("new style mapping missing")
	}
	// Alter a base definition without flattening the derived style or character override.
	v, err = s.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{{Type: "define_style", StyleDefinition: &StyleDefinition{ID: base, Kind: "paragraph", Run: &InlineStyle{Font: "새 글꼴"}}}}}, "ai")
	if err != nil {
		t.Fatal(err)
	}
	r = v.Blocks[0].Paragraph.Runs[0]
	if r.Font != "새 글꼴" || r.SizeHalfPoints != 32 || !r.Underline {
		t.Fatal("style modification lost inheritance", r)
	}
	reopened, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if len(mustSnapshot(t, reopened).Styles) != 3 {
		t.Fatal("style catalog lost after reopen")
	}
	historyRestore(t, reopened, "undo")
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, path)) {
		t.Fatal("style undo did not restore original whole package")
	}
	historyRestore(t, reopened, "redo")
	if mustSnapshot(t, reopened).Blocks[0].Paragraph.Runs[0].CharacterStyleID != accent {
		t.Fatal("style redo failed")
	}
}
func TestStyleDefinitionsRejectCyclesUnknownAndWrongKindAtomically(t *testing.T) {
	s, path := createTest(t)
	v := mustSnapshot(t, s)
	base, derived := "Base", "Derived"
	v, err := s.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
		{Type: "define_style", StyleDefinition: &StyleDefinition{ID: base, Name: "Base", Kind: "paragraph"}},
		{Type: "define_style", StyleDefinition: &StyleDefinition{ID: derived, Name: "Derived", Kind: "paragraph", BasedOn: &base}},
	}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	before := fileBytes(t, path)
	for _, d := range []StyleDefinition{{ID: base, Kind: "paragraph", BasedOn: &derived}, {ID: "UnknownBase", Name: "x", Kind: "paragraph", BasedOn: newString("missing")}, {ID: base, Kind: "character"}, {ID: "Bad", Name: "bad", Kind: "character", Paragraph: &ParagraphFormat{Align: "center"}}} {
		_, err = s.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{{Type: "define_style", StyleDefinition: &d}}}, "human")
		if err == nil {
			t.Fatal("invalid style accepted", d)
		}
		if !bytes.Equal(before, fileBytes(t, path)) || mustSnapshot(t, s).Revision != v.Revision {
			t.Fatal("invalid style mutated file")
		}
	}
	p := v.Blocks[0].Paragraph
	input := paragraphPlan(Snapshot{ID: v.ID, Revision: v.Revision, Blocks: v.Blocks[:1]}, ParagraphContent{SourceID: p.ID, Format: &ParagraphFormat{StyleID: newString("missing")}, Runs: []RunContent{{SourceID: p.Runs[0].ID, Text: "wrong"}}})
	if _, err = s.Apply(context.Background(), input, "human"); err == nil {
		t.Fatal("unknown style reference accepted")
	}
	input.Operations[0].Paragraphs[0].Format.StyleID = &base
	input.Operations[0].Paragraphs[0].Runs[0].Style = &InlineStyle{StyleID: &base}
	if _, err = s.Apply(context.Background(), input, "human"); err == nil {
		t.Fatal("paragraph style applied as character style")
	}
}
func newString(s string) *string { return &s }

func TestStyleParagraphPropertiesResumeInheritanceIndependently(t *testing.T) {
	ctx := context.Background()
	_, path := withDocument(t, bodyXML(`<w:p><w:pPr><w:pStyle w:val="Child"/></w:pPr><w:r><w:t>child</w:t></w:r></w:p>
<w:p><w:pPr><w:pStyle w:val="Child"/><w:bidi w:val="0"/><w:jc w:val="center"/><w:textDirection w:val="lrTb"/></w:pPr><w:r><w:t>direct</w:t></w:r></w:p>`))
	styles := []byte(`<w:styles xmlns:w="` + wordNS + `" xmlns:x="urn:style-extensions">
<w:style w:type="paragraph" w:styleId="Base"><w:name w:val="Base"/><w:pPr><w:bidi/><w:jc w:val="end"/><w:textDirection w:val="tbRl"/></w:pPr></w:style>
<w:style w:type="paragraph" w:styleId="Child"><w:name w:val="Child"/><w:basedOn w:val="Base"/><w:pPr><w:bidi w:val="0"/><w:spacing w:after="100"/><w:jc w:val="center"/><w:textDirection w:val="lrTb"/></w:pPr><w:rPr><w:b/><w:lang w:val="en-US" w:eastAsia="ko-KR"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="Protected"><w:name w:val="Protected"/><w:pPr><w:jc w:val="center" x:meta="keep"/></w:pPr></w:style>
<w:style w:type="character" w:styleId="Character"><w:name w:val="Character"/></w:style>
</w:styles>`)
	rels := []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="styles" Type="` + officeRelNS + `/styles" Target="styles.xml"/></Relationships>`)
	rewritePackage(t, path, func(_ string, b []byte) []byte { return b }, map[string][]byte{"word/styles.xml": styles, documentRelationships: rels})
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	before, original, originalPackage := mustSnapshot(t, s), fileBytes(t, path), s.pkg
	apply := func(view Snapshot, definition StyleDefinition) (Snapshot, error) {
		return s.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
			{Type: "define_style", StyleDefinition: &definition},
		}}, "human")
	}
	for _, bad := range []StyleDefinition{
		{ID: "Child", Kind: "paragraph", ClearParagraph: []string{"align", "align"}},
		{ID: "Child", Kind: "paragraph", ClearParagraph: []string{"unknown"}},
		{ID: "Child", Kind: "paragraph", ClearParagraph: []string{"align"}, Paragraph: &ParagraphFormat{Align: "end"}},
		{ID: "Protected", Kind: "paragraph", ClearParagraph: []string{"align"}},
		{ID: "Character", Kind: "character", ClearParagraph: []string{"align"}},
	} {
		if _, err := apply(before, bad); err == nil || !bytes.Equal(original, fileBytes(t, path)) || mustSnapshot(t, s).Revision != before.Revision {
			t.Fatal("invalid removal changed the package", bad)
		}
	}
	operation := StyleDefinition{ID: "Child", Kind: "paragraph", ClearParagraph: []string{"align", "bidi", "textDirection"}}
	after, err := apply(before, operation)
	if err != nil {
		t.Fatal(err)
	}
	direct := after.Blocks[1].Paragraph.Layout
	if direct.Align != "center" || direct.Bidi || direct.TextDirection != "lrTb" {
		t.Fatal("direct paragraph overrides changed", direct)
	}
	child := after.Blocks[0].Paragraph
	if child.Layout.Align != "end" || !child.Layout.Bidi || child.Layout.TextDirection != "tbRl" ||
		child.Layout.After == nil || *child.Layout.After != 100 || !child.Runs[0].Bold || child.Runs[0].EastAsiaLang != "ko-KR" {
		t.Fatal("inheritance or unrelated properties were lost", child)
	}
	declared := after.Styles[2].Paragraph
	if after.Styles[2].ID != "Child" || declared.Align != "" || declared.Bidi != nil || declared.TextDirection != "" {
		t.Fatal("definition still advertises a direct override", declared)
	}
	for _, part := range originalPackage.parts {
		if part.header.Name != "word/styles.xml" && !bytes.Equal(part.data, s.pkg.partData(part.header.Name, nil)) {
			t.Fatal("unrelated part changed", part.header.Name)
		}
	}
	if _, err := apply(before, operation); err == nil {
		t.Fatal("stale removal accepted")
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if reopened, want := mustSnapshot(t, reopened).Blocks[0].Paragraph.Layout, child.Layout; reopened.Align != want.Align || !reopened.Bidi || reopened.TextDirection != want.TextDirection {
		t.Fatal("inheritance did not survive reopening")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, path)) {
		t.Fatal("undo did not restore exact bytes")
	}
}

func TestFollowingStyleDefinitionPersistsRestoresAndPreservesUnchangedParts(t *testing.T) {
	ctx := context.Background()
	_, path := createTest(t)
	styles := []byte(`<w:styles xmlns:w="` + wordNS + `" xmlns:x="urn:keep">
<w:style w:type="paragraph" w:styleId="Heading"><w:name w:val="Heading"/><x:next x:val="opaque"/><w:uiPriority w:val="7"/><w:rPr><w:lang w:val="en-GB" w:eastAsia="ko-KR"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="Original"><w:name w:val="Original"/></w:style>
<w:style w:type="paragraph" w:styleId="Protected"><w:name w:val="Protected"/><w:next w:val="Original" x:metadata="opaque"/></w:style>
<w:style w:type="character" w:styleId="Accent"><w:name w:val="Accent"/></w:style>
</w:styles>`)
	rels := []byte(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="styles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`)
	rewritePackage(t, path, func(_ string, b []byte) []byte { return b }, map[string][]byte{"word/styles.xml": styles, "word/_rels/document.xml.rels": rels})
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	base := mustSnapshot(t, s)
	protected := func(v Snapshot) bool {
		for _, style := range v.Styles {
			if style.ID == "Protected" {
				return style.NextStyleProtected && style.Editable
			}
		}
		return false
	}
	if !protected(base) {
		t.Fatal("protected next link was not identified")
	}
	originalPackage, originalBytes := s.pkg, fileBytes(t, path)
	apply := func(v Snapshot, defs ...StyleDefinition) (Snapshot, error) {
		ops := make([]Operation, len(defs))
		for i := range defs {
			ops[i] = Operation{Type: "define_style", StyleDefinition: &defs[i]}
		}
		return s.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: ops}, "human")
	}
	for _, def := range []StyleDefinition{
		{ID: "Heading", Kind: "paragraph", NextStyleID: newString("Missing")},
		{ID: "Heading", Kind: "paragraph", NextStyleID: newString("Accent")},
		{ID: "Accent", Kind: "character", NextStyleID: newString("")},
		{ID: "Protected", Kind: "paragraph", NextStyleID: newString("")},
	} {
		if _, err := apply(base, StyleDefinition{ID: "Original", Kind: "paragraph", Name: "Should not save"}, def); err == nil {
			t.Fatalf("invalid next-style batch accepted: %+v", def)
		}
		if !bytes.Equal(originalBytes, fileBytes(t, path)) || mustSnapshot(t, s).Revision != base.Revision {
			t.Fatal("invalid next-style batch changed the file or revision")
		}
	}

	changed, err := apply(base,
		StyleDefinition{ID: "Heading", Kind: "paragraph", NextStyleID: newString("Body")},
		StyleDefinition{ID: "Body", Kind: "paragraph", Name: "Body", NextStyleID: newString("Heading")},
		StyleDefinition{ID: "Original", Kind: "paragraph", NextStyleID: newString("Original")},
	)
	if err != nil {
		t.Fatal(err)
	}
	for i, part := range originalPackage.parts {
		if part.header.Name != "word/styles.xml" && !bytes.Equal(part.data, s.pkg.parts[i].data) {
			t.Fatal("unrelated part changed", part.header.Name)
		}
	}
	for _, keep := range []string{`<x:next x:val="opaque"/>`, `<w:uiPriority w:val="7"/>`, `<w:lang w:val="en-GB" w:eastAsia="ko-KR"/>`, `<w:next w:val="Original" x:metadata="opaque"/>`} {
		if !bytes.Contains(s.pkg.styleData(), []byte(keep)) {
			t.Fatal("original style metadata lost", keep)
		}
	}
	if _, err := apply(base, StyleDefinition{ID: "Heading", Kind: "paragraph", NextStyleID: newString("")}); err == nil {
		t.Fatal("stale style change accepted")
	}
	for _, style := range changed.Styles {
		if style.ID == "Original" && (style.NextStyleID != "Original" || style.Following != nil) {
			t.Fatal("self link was not retained", style)
		}
	}
	resaved, err := apply(changed, StyleDefinition{ID: "Heading", Kind: "paragraph", Name: "새 제목"})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	lookup := func(v Snapshot) StyleInfo {
		for _, style := range v.Styles {
			if style.ID == "Heading" {
				return style
			}
		}
		t.Fatal("heading style missing")
		return StyleInfo{}
	}
	heading := lookup(mustSnapshot(t, reopened))
	if heading.NextStyleID != "Body" || heading.Following == nil || heading.Following.ID != "Body" || heading.Name != "새 제목" {
		t.Fatal("omitted link or resolved next style did not survive reopen", heading)
	}
	cleared, err := apply(resaved, StyleDefinition{ID: "Heading", Kind: "paragraph", NextStyleID: newString("")})
	if err != nil {
		t.Fatal(err)
	}
	if heading := lookup(cleared); heading.NextStyleID != "" || heading.Following != nil {
		t.Fatal("explicit link survived removal", heading)
	}
	historyRestore(t, s, "undo")
	if heading := lookup(mustSnapshot(t, s)); heading.NextStyleID != "Body" {
		t.Fatal("undo did not restore the saved link", heading)
	}
	historyRestore(t, s, "redo")
	if heading := lookup(mustSnapshot(t, s)); heading.NextStyleID != "" {
		t.Fatal("redo did not remove the saved link", heading)
	}
}

func TestStyleDefinitionsPreserveAliasedPartAndOpaqueMetadata(t *testing.T) {
	_, path := createTest(t)
	styles := []byte(`<q:styles xmlns:q="` + wordNS + `"><q:style q:type="paragraph" q:styleId="Body" q:customStyle="1"><q:name q:val="Old"/><q:uiPriority q:val="7"/><q:rPr><q:lang q:val="ko-KR"/></q:rPr></q:style></q:styles>`)
	rels := []byte(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="styles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="design.xml"/></Relationships>`)
	rewritePackage(t, path, func(_ string, b []byte) []byte { return b }, map[string][]byte{"word/design.xml": styles, "word/_rels/document.xml.rels": rels, "customXml/keep.xml": []byte(`<keep>untouched</keep>`)})
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	v := mustSnapshot(t, s)
	old := s.pkg
	yes := true
	_, err = s.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{{Type: "define_style", StyleDefinition: &StyleDefinition{ID: "Body", Name: "New", Kind: "paragraph", Run: &InlineStyle{Bold: &yes}}}}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	if s.pkg.stylesPath != "word/design.xml" {
		t.Fatal("style part mapping changed")
	}
	for i, part := range old.parts {
		if part.header.Name != "word/design.xml" && !bytes.Equal(part.data, s.pkg.parts[i].data) {
			t.Fatal("unrelated part changed", part.header.Name)
		}
	}
	for _, keep := range []string{`q:customStyle="1"`, `<q:uiPriority q:val="7"/>`, `<q:lang q:val="ko-KR"/>`} {
		if !strings.Contains(string(s.pkg.styleData()), keep) {
			t.Fatal("style metadata lost", keep)
		}
	}
}
func TestStyleCreationHandlesSelfClosingRoot(t *testing.T) {
	data := []byte(`<w:styles xmlns:w="` + wordNS + `"/>`)
	root, err := parseXML(data)
	if err != nil {
		t.Fatal(err)
	}
	out, err := patchStyle(root, data, StyleDefinition{ID: "Custom", Name: "새 스타일", Kind: "paragraph"})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseXML(out)
	if err != nil || parsed.child("style") == nil {
		t.Fatalf("invalid style root %s %v", out, err)
	}
}

func TestStyleDefinitionsEditScriptFontsWithoutFlatteningInheritedOrDirectFormatting(t *testing.T) {
	ctx := context.Background()
	_, filename := withDocument(t, bodyXML(`<w:p><w:pPr><w:pStyle w:val="BodyDerived"/></w:pPr>
<w:r><w:t>Inherited 한글</w:t></w:r>
<w:r><w:rPr><w:rStyle w:val="Accent"/></w:rPr><w:t>Styled 한글</w:t></w:r>
<w:r><w:rPr><w:rStyle w:val="Accent"/><w:rFonts w:eastAsia="Direct Korean"/></w:rPr><w:t>Direct 한글</w:t></w:r></w:p>`))
	styles := []byte(`<w:styles xmlns:w="` + wordNS + `">
<w:style w:type="paragraph" w:styleId="BodyBase"><w:name w:val="Body base"/><w:rPr>
<w:rFonts w:ascii="Body Latin" w:hAnsi="Body Latin" w:eastAsia="Body Korean" w:cs="Body complex" w:cstheme="minorBidi" w:hint="eastAsia"/>
<w:lang w:val="en-US" w:eastAsia="ko-KR" w:bidi="ar-SA"/>
</w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="BodyDerived"><w:name w:val="Body derived"/><w:basedOn w:val="BodyBase"/></w:style>
<w:style w:type="character" w:styleId="Accent"><w:name w:val="Accent"/><w:rPr>
<w:rFonts w:ascii="Accent Latin" w:hAnsi="Accent Latin" w:asciiTheme="majorAscii" w:hAnsiTheme="majorHAnsi" w:eastAsia="Accent Korean" w:cs="Accent complex"/>
<w:i/>
</w:rPr></w:style></w:styles>`)
	rels := []byte(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="styles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`)
	rewritePackage(t, filename, func(_ string, data []byte) []byte { return data }, map[string][]byte{
		"word/styles.xml": styles, "word/_rels/document.xml.rels": rels,
	})
	session, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	before := fileBytes(t, filename)
	original := session.pkg
	current := mustSnapshot(t, session)
	assertStyles := func(v Snapshot, bodyKorean, accentKorean string) {
		t.Helper()
		catalog := map[string]StyleInfo{}
		for _, style := range v.Styles {
			catalog[style.ID] = style
		}
		if catalog["BodyBase"].Run.EastAsiaFont != bodyKorean || catalog["Accent"].Run.EastAsiaFont != accentKorean ||
			catalog["BodyDerived"].BasedOn != "BodyBase" {
			t.Fatal("catalog lost imported or inherited style properties", catalog)
		}
	}
	assertStyles(current, "Body Korean", "Accent Korean")
	v, err := session.Apply(ctx, ApplyInput{SessionID: current.ID, BaseRevision: current.Revision, Operations: []Operation{
		{Type: "define_style", StyleDefinition: &StyleDefinition{ID: "BodyBase", Kind: "paragraph", Run: &InlineStyle{LatinFont: "New Latin"}}},
		{Type: "define_style", StyleDefinition: &StyleDefinition{ID: "Accent", Kind: "character", Run: &InlineStyle{EastAsiaFont: "New Korean"}}},
	}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	assertStyles(v, "Body Korean", "New Korean")
	runs := v.Blocks[0].Paragraph.Runs
	if runs[0].Font != "New Latin" || runs[0].EastAsiaFont != "Body Korean" || runs[1].EastAsiaFont != "New Korean" ||
		!runs[1].Italic || runs[2].EastAsiaFont != "Direct Korean" {
		t.Fatalf("font update lost inheritance, character styling or direct override: %+v", runs)
	}
	for _, part := range original.parts {
		if name := part.header.Name; name != "word/styles.xml" && !bytes.Equal(part.data, session.pkg.partData(name, nil)) {
			t.Fatal("unrelated package member changed", name)
		}
	}
	base := session.pkg.styles.byID["BodyBase"].child("rPr")
	baseFonts := base.child("rFonts")
	accent := session.pkg.styles.byID["Accent"].child("rPr").child("rFonts")
	if baseFonts.attr("ascii") != "New Latin" || baseFonts.attr("hAnsi") != "New Latin" ||
		baseFonts.attr("cs") != "Body complex" || baseFonts.attr("cstheme") != "minorBidi" ||
		baseFonts.attr("hint") != "eastAsia" || base.child("lang").attr("bidi") != "ar-SA" ||
		accent.attr("asciiTheme") != "majorAscii" || accent.attr("hAnsiTheme") != "majorHAnsi" ||
		accent.attr("cs") != "Accent complex" {
		t.Fatal("scoped edit lost unrelated font, theme or language metadata")
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	assertStyles(mustSnapshot(t, reopened), "Body Korean", "New Korean")
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo did not restore imported style package bytes")
	}
}

func TestStyleDefinitionsInheritGroupedParagraphLengths(t *testing.T) {
	const styles = `<w:styles xmlns:w="` + wordNS + `" xmlns:other="urn:other">
<w:style w:type="paragraph" w:styleId="Child"><w:name w:val="Child"/><w:pPr>
<w:spacing w:before="120" w:after="180" w:afterAutospacing="1" w:line="360" w:lineRule="auto" other:line="keep"/>
<w:ind w:start="280" w:startChars="12" w:right="110" w:hanging="80" w:hangingChars="20"/>
</w:pPr></w:style></w:styles>`
	data := []byte(styles)
	root, err := parseXML(data)
	if err != nil {
		t.Fatal(err)
	}
	zero, line := 0, 240
	for _, f := range []ParagraphFormat{{Left: &zero}, {Hanging: &zero}, {Line: &line, LineRule: "exact"}} {
		if _, err := patchStyle(root, data, StyleDefinition{ID: "Child", Kind: "paragraph",
			ClearParagraph: []string{"left", "firstLine", "line"}, Paragraph: &f}); err == nil {
			t.Fatal("the same property cannot be set and inherited", f)
		}
	}
	edited, err := patchStyle(root, data, StyleDefinition{ID: "Child", Kind: "paragraph",
		ClearParagraph: []string{"left", "firstLine", "after", "line"}, Paragraph: &ParagraphFormat{Before: &zero}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := parseXML(edited)
	if err != nil {
		t.Fatal(err)
	}
	props := result.child("style").child("pPr")
	ind, spacing := props.child("ind"), props.child("spacing")
	if ind.attr("right") != "110" || spacing.attr("before") != "0" || attribute(spacing, "urn:other", "line") != "keep" {
		t.Fatalf("sibling values, explicit zero or protected namespace were lost: %s", edited)
	}
	for _, attr := range []string{"left", "start", "startChars", "firstLine", "hanging", "hangingChars"} {
		if ind.attr(attr) != "" {
			t.Fatalf("unexpected indent override %s: %s", attr, edited)
		}
	}
	for _, attr := range []string{"after", "afterAutospacing", "line", "lineRule"} {
		if spacing.attr(attr) != "" {
			t.Fatalf("unexpected spacing override %s: %s", attr, edited)
		}
	}
	cleared, err := paragraphProperties(props, edited, nil, "right", "before")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cleared, ":ind") || !strings.Contains(cleared, `other:line="keep"`) {
		t.Fatalf("empty ind element was not pruned or opaque attribute was lost: %s", cleared)
	}
}

func TestImportedLogicalIndentsFollowFinalParagraphDirection(t *testing.T) {
	parse := func(raw string) *node {
		t.Helper()
		props, err := parseXML([]byte(`<w:pPr xmlns:w="` + wordNS + `">` + raw + `</w:pPr>`))
		if err != nil {
			t.Fatal(err)
		}
		return props
	}
	base := parse(`<w:ind w:start="720" w:end="360"/>`)
	rtl := parse(`<w:bidi/>`)
	layout := ParagraphLayout{}
	applyParagraphPreview(&layout, base)
	applyParagraphPreview(&layout, rtl)
	layout.resolveParagraphIndent()
	if !layout.Bidi || layout.Left == nil || *layout.Left != 360 || layout.Right == nil || *layout.Right != 720 {
		t.Fatalf("logical indent did not follow the final direction: %+v", layout)
	}
}
