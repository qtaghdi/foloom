package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestInsertTableOfContentsPersistsAndUndoes(t *testing.T) {
	ctx := context.Background()
	s, filename := withDocument(t, bodyXML(`<w:p><w:r><w:t>Contents here</w:t></w:r></w:p><w:p><w:pPr><w:outlineLvl w:val="0"/></w:pPr><w:r><w:t>개요 &amp; 목적</w:t></w:r></w:p><w:p><w:pPr><w:outlineLvl w:val="1"/></w:pPr><w:r><w:t>절차</w:t></w:r></w:p><w:p><w:pPr><w:outlineLvl w:val="3"/></w:pPr><w:r><w:t>Excluded</w:t></w:r></w:p>`))
	before := fileBytes(t, filename)
	insert := func(s *Session, index int) (Snapshot, error) {
		v := mustSnapshot(t, s)
		return s.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{{
			Type: "update_reference", TargetID: v.Blocks[index].ID, Reference: &ReferenceEdit{Action: "insert_toc"},
		}}}, "human")
	}
	if _, err := insert(s, 0); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	v := mustSnapshot(t, reopened)
	toc := v.Blocks[0].Paragraph.Runs[0].Object
	if v.Blocks[0].Paragraph.Runs[0].Editable || toc == nil || toc.Kind != "toc" || !toc.Editable || toc.Text != "개요 & 목적\n  절차" ||
		!strings.Contains(string(reopened.pkg.document), escapeText(headingTOCInstruction)) {
		t.Fatalf("unexpected native table of contents: %+v", toc)
	}
	saved := fileBytes(t, filename)
	if _, err := insert(reopened, 1); err == nil {
		t.Fatal("a second table of contents was accepted")
	}
	if !bytes.Equal(saved, fileBytes(t, filename)) {
		t.Fatal("refusing a duplicate changed the source")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo did not restore the original source")
	}
}

func TestDetectExistingComplexTableOfContentsWithSplitInstruction(t *testing.T) {
	root, err := parseXML([]byte(bodyXML(`<w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText> TO</w:instrText></w:r><w:r><w:instrText>C \o "1-3"</w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r></w:p><w:p><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`)))
	if err != nil {
		t.Fatal(err)
	}
	if !hasTableOfContents(root.child("body")) {
		t.Fatal("split native TOC instruction was missed")
	}
}

func TestRefreshTableOfContentsKeepsNativeFieldAndRebuildsLabels(t *testing.T) {
	ctx := context.Background()
	s, filename := withDocument(t, bodyXML(`<w:p><w:r><w:t>start</w:t></w:r></w:p><w:p><w:pPr><w:outlineLvl w:val="0"/></w:pPr><w:r><w:t>old heading</w:t></w:r></w:p>`))
	apply := func(v Snapshot, op Operation) Snapshot {
		t.Helper()
		snapshot, err := s.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{op}}, "human")
		if err != nil {
			t.Fatal(err)
		}
		return snapshot
	}
	v := mustSnapshot(t, s)
	v = apply(v, Operation{Type: "update_reference", TargetID: v.Blocks[0].ID, Reference: &ReferenceEdit{Action: "insert_toc"}})
	heading := v.Blocks[2].Paragraph.Runs[0]
	v = apply(v, Operation{Type: "replace_run_text", TargetID: heading.ID, ExpectedText: heading.Text, Text: "새 제목"})
	before := fileBytes(t, filename)
	refresh := Operation{Type: "update_reference", TargetID: v.Blocks[0].Paragraph.Runs[0].ID, Reference: &ReferenceEdit{Action: "update_toc"}}
	if !v.Blocks[0].Paragraph.Runs[0].Object.Editable || v.Blocks[0].Paragraph.Runs[0].Object.Text != "old heading" {
		t.Fatal("original TOC cache was not present")
	}
	v = apply(v, refresh)
	if v.Blocks[0].Paragraph.Runs[0].Object.Text != "새 제목" {
		t.Fatal("table of contents did not gather the updated heading")
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	if v := mustSnapshot(t, reopened); v.Blocks[0].Paragraph.Runs[0].Object.Text != "새 제목" ||
		!strings.Contains(string(reopened.pkg.document), escapeText(headingTOCInstruction)) {
		t.Fatal("saved DOCX lost native instruction or cached headings")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo changed the saved heading along with the table of contents")
	}
}

func TestRefreshTableOfContentsDoesNotExposeLockedOrComplexField(t *testing.T) {
	s, _ := withDocument(t, bodyXML(`<w:p><w:fldSimple w:dirty="true" w:fldLock="true" w:instr="`+escapeText(headingTOCInstruction)+`"><w:r><w:t>protected cache</w:t></w:r></w:fldSimple></w:p>`))
	v := mustSnapshot(t, s)
	run := v.Blocks[0].Paragraph.Runs[0]
	if run.Object == nil || run.Object.Editable {
		t.Fatal("protected native table of contents was exposed as editable")
	}
	if _, err := s.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{{
		Type: "update_reference", TargetID: run.ID, Reference: &ReferenceEdit{Action: "update_toc"},
	}}}, "human"); err == nil {
		t.Fatal("protected native table of contents could be changed")
	}
}

const writerHeadingTOC = `<w:sdt><w:sdtPr><w:docPartObj><w:docPartGallery w:val="Table of Contents"/><w:docPartUnique w:val="true"/></w:docPartObj></w:sdtPr><w:sdtContent><w:p>
<w:pPr><w:pStyle w:val="Normal"/><w:rPr/></w:pPr>
<w:r><w:fldChar w:fldCharType="begin"/></w:r>
<w:r><w:rPr/><w:instrText xml:space="preserve"> TOC \z \o "1-3" \u \h</w:instrText></w:r>
<w:r><w:rPr/><w:fldChar w:fldCharType="separate"/></w:r>
<w:r><w:rPr><w:b/></w:rPr><w:t>First Heading</w:t><w:br/><w:t>Second Heading</w:t></w:r>
<w:r><w:rPr/><w:fldChar w:fldCharType="end"/></w:r>
</w:p></w:sdtContent></w:sdt>`

func TestWriterTableOfContentsRefreshPreservesControlAndField(t *testing.T) {
	ctx := context.Background()
	session, path := withDocument(t, bodyXML(writerHeadingTOC+
		`<w:p><w:pPr><w:outlineLvl w:val="0"/></w:pPr><w:r><w:t>Revised First Heading</w:t></w:r></w:p>`+
		`<w:p><w:pPr><w:outlineLvl w:val="1"/></w:pPr><w:r><w:t>Second Heading</w:t></w:r></w:p>`))
	before := fileBytes(t, path)
	v := mustSnapshot(t, session)
	first := v.Blocks[0].Paragraph
	run := first.Runs[0]
	if first.StructureEditable || run.Editable || run.Object == nil || !run.Object.Editable ||
		run.Object.Text != "First Heading\nSecond Heading" {
		t.Fatal("Writer heading TOC should be visible and refreshable without exposing text editing")
	}
	beforeXML := bytes.Clone(session.pkg.document)
	input := ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{{
		Type: "update_reference", TargetID: run.ID, Reference: &ReferenceEdit{Action: "update_toc"},
	}}}
	current, err := session.Apply(ctx, input, "human")
	if err != nil {
		t.Fatal(err)
	}
	want := "Revised First Heading\n  Second Heading"
	if current.Blocks[0].Paragraph.Runs[0].Object.Text != want {
		t.Fatal("refresh did not gather current outline levels")
	}
	oldResult := `<w:t>First Heading</w:t><w:br/><w:t>Second Heading</w:t>`
	expected := bytes.Replace(beforeXML, []byte(oldResult), []byte(inlineXML(want)), 1)
	if !bytes.Equal(session.pkg.document, expected) {
		t.Fatal("refresh changed Writer wrapper, field code, style, or unrelated XML")
	}
	saved := fileBytes(t, path)
	if _, err := session.Apply(ctx, input, "human"); err == nil || !bytes.Equal(saved, fileBytes(t, path)) {
		t.Fatal("stale refresh changed source")
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustSnapshot(t, reopened).Blocks[0].Paragraph.Runs[0].Object.Text; got != want {
		t.Fatal("Writer TOC refresh did not survive reopening", got)
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(before, fileBytes(t, path)) {
		t.Fatal("undo did not restore the exact original document")
	}
}

func TestWriterTableOfContentsProtectsLocksAndNonPlainCaches(t *testing.T) {
	for name, markup := range map[string]string{
		"locked field":        strings.Replace(writerHeadingTOC, `w:fldCharType="begin"`, `w:fldCharType="begin" w:fldLock="1"`, 1),
		"locked control":      strings.Replace(writerHeadingTOC, `</w:sdtPr>`, `<w:lock w:val="sdtContentLocked"/></w:sdtPr>`, 1),
		"linked entry":        strings.Replace(writerHeadingTOC, `<w:t>First Heading</w:t>`, `<w:hyperlink w:anchor="_Toc1"><w:r><w:t>First Heading</w:t></w:r></w:hyperlink>`, 1),
		"page column":         strings.Replace(writerHeadingTOC, `<w:t>First Heading</w:t>`, `<w:t>First Heading</w:t><w:tab/><w:t>1</w:t>`, 1),
		"multiple paragraphs": strings.Replace(writerHeadingTOC, `<w:t>First Heading</w:t>`, `<w:t>First Heading</w:t></w:r></w:p><w:p><w:r>`, 1),
		"comment range":       `<w:commentRangeStart w:id="1"/>` + writerHeadingTOC + `<w:commentRangeEnd w:id="1"/>`,
	} {
		t.Run(name, func(t *testing.T) {
			s, path := withDocument(t, bodyXML(markup+`<w:p><w:pPr><w:outlineLvl w:val="0"/></w:pPr><w:r><w:t>Heading</w:t></w:r></w:p>`))
			v := mustSnapshot(t, s)
			for _, block := range v.Blocks {
				for _, run := range block.Paragraph.Runs {
					if run.Object != nil && run.Object.Kind == "toc" && run.Object.Editable {
						t.Fatal("unsafe Writer TOC offered refresh")
					}
				}
			}
			before := fileBytes(t, path)
			op := Operation{Type: "update_reference", TargetID: v.Blocks[0].Paragraph.Runs[0].ID, Reference: &ReferenceEdit{Action: "update_toc"}}
			if _, err := s.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{op}}, "human"); err == nil ||
				!bytes.Equal(before, fileBytes(t, path)) {
				t.Fatal("protected refresh did not reject atomically")
			}
		})
	}
}

func TestWriterTableOfContentsSharesProjectedBlockIndices(t *testing.T) {
	for name, index := range map[string]string{
		"plain":  writerHeadingTOC,
		"opaque": strings.Replace(writerHeadingTOC, `<w:t>First Heading</w:t>`, `<w:tab/><w:t>First Heading</w:t>`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := withDocument(t, bodyXML(index+
				`<w:p><w:pPr><w:sectPr><w:type w:val="nextPage"/></w:sectPr></w:pPr><w:r><w:t>Section one</w:t></w:r></w:p>`+
				`<w:p><w:bookmarkStart w:id="1" w:name="section_two"/><w:r><w:t>Section two</w:t></w:r><w:bookmarkEnd w:id="1"/></w:p>`+
				`<w:sectPr/>`))
			v := mustSnapshot(t, s)
			boundary := 0
			if name == "plain" {
				boundary = 1
			}
			if len(v.Blocks) != boundary+2 || len(v.Sections) != 2 || v.Sections[0].EndBlock != boundary ||
				v.Sections[1].StartBlock != boundary+1 || v.Sections[1].EndBlock != boundary+1 {
				t.Fatal("body and section indices do not agree", v.Sections)
			}
			if len(v.Bookmarks) != 1 || v.Bookmarks[0].Name != "section_two" ||
				v.Bookmarks[0].ParagraphID != v.Blocks[boundary+1].Paragraph.ID {
				t.Fatal("bookmark after index points at the wrong block", v.Bookmarks)
			}
		})
	}
}

const writerPaginatedTOC = `<w:sdt><w:sdtPr><w:docPartObj><w:docPartGallery w:val="Table of Contents"/><w:docPartUnique w:val="true"/></w:docPartObj></w:sdtPr><w:sdtContent>
<w:p><w:r><w:t>Contents</w:t></w:r></w:p>
<w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r>
<w:r><w:instrText xml:space="preserve"> TOC \f \o</w:instrText></w:r><w:r><w:instrText xml:space="preserve"> "1-3" \h</w:instrText></w:r>
<w:r><w:fldChar w:fldCharType="separate"/></w:r>
<w:hyperlink w:anchor="_Toc123"><w:r><w:rPr><w:i/></w:rPr><w:t>Old second</w:t><w:tab/><w:t>4</w:t></w:r></w:hyperlink></w:p>
<w:p><w:hyperlink w:anchor="FirstLink"><w:r><w:t>Old first</w:t></w:r><w:r><w:tab/><w:t>2</w:t></w:r></w:hyperlink>
<w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>
</w:sdtContent></w:sdt>`

const writerPaginatedHeadings = `<w:p><w:pPr><w:outlineLvl w:val="0"/></w:pPr><w:bookmarkStart w:id="1" w:name="FirstLink"/><w:r><w:t>First &amp; edited</w:t></w:r><w:bookmarkEnd w:id="1"/></w:p>
<w:p><w:pPr><w:outlineLvl w:val="1"/></w:pPr><w:bookmarkStart w:id="2" w:name="_Toc123"/><w:r><w:t>Second edited</w:t></w:r><w:bookmarkEnd w:id="2"/></w:p>`

const tocNestedPage = `</w:r><w:r><w:fldChar w:fldCharType="begin" w:dirty="true"/></w:r>
<w:r><w:instrText xml:space="preserve"> PAGE</w:instrText></w:r>
<w:r><w:instrText xml:space="preserve">REF _Toc123 \h \* MERGEFORMAT </w:instrText></w:r>
<w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:rPr><w:noProof/></w:rPr><w:t>4</w:t></w:r>
<w:r><w:fldChar w:fldCharType="end"/>`

func paginatedTOCWithNestedPage() string {
	cache := strings.Replace(writerPaginatedTOC, `<w:tab/><w:t>4</w:t>`, `<w:tab/>`+tocNestedPage, 1)
	cache = strings.Replace(cache, `<w:sdtPr>`, `<w:sdtPr><w:id w:val="-1024"/>`, 1)
	return strings.Replace(cache, "</w:hyperlink>\n<w:r><w:fldChar w:fldCharType=\"end\"/>",
		"</w:hyperlink></w:p>\n<w:p><w:r><w:fldChar w:fldCharType=\"end\"/>", 1)
}

func TestWriterPaginatedTableOfContentsRefreshesLinkedLabelsOnly(t *testing.T) {
	for name, cache := range map[string]string{"plain page": writerPaginatedTOC, "nested PAGEREF": paginatedTOCWithNestedPage()} {
		t.Run(name, func(t *testing.T) { checkPaginatedTOCLabelRefresh(t, cache) })
	}
}

func checkPaginatedTOCLabelRefresh(t *testing.T, cache string) {
	t.Helper()
	ctx := context.Background()
	session, path := withDocument(t, bodyXML(cache+writerPaginatedHeadings))
	before := fileBytes(t, path)
	beforeXML := bytes.Clone(session.pkg.document)
	v := mustSnapshot(t, session)
	run := v.Blocks[0].Paragraph.Runs[0]
	if run.Editable || run.Object == nil || !run.Object.Editable ||
		run.Object.Text != "Contents\nOld second\t4\nOld first\t2" {
		t.Fatal("linked cache and cached page values were not projected", run)
	}
	input := ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{{
		Type: "update_reference", TargetID: run.ID, Reference: &ReferenceEdit{Action: "update_toc"},
	}}}
	current, err := session.Apply(ctx, input, "human")
	if err != nil {
		t.Fatal(err)
	}
	want := "Contents\nSecond edited\t4\nFirst & edited\t2"
	if current.Blocks[0].Paragraph.Runs[0].Object.Text != want {
		t.Fatal("stored labels were not resolved in cached entry order")
	}
	wantXML := bytes.Replace(beforeXML, []byte(">Old second<"), []byte(">Second edited<"), 1)
	wantXML = bytes.Replace(wantXML, []byte(">Old first<"), []byte(">First &amp; edited<"), 1)
	if !bytes.Equal(wantXML, session.pkg.document) {
		t.Fatal("refresh rewrote pages, links, formatting, or field structure")
	}
	reopened, err := Open(ctx, path)
	if err != nil || mustSnapshot(t, reopened).Blocks[0].Paragraph.Runs[0].Object.Text != want {
		t.Fatal("failed to reopen refreshed cache", err)
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(before, fileBytes(t, path)) {
		t.Fatal("undo changed original bytes")
	}
}

func TestWriterPaginatedTableOfContentsProtectsUnsafeEntry(t *testing.T) {
	nested := paginatedTOCWithNestedPage()
	for name, content := range map[string]string{
		"enclosing field": `<w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText> IF 1 = 1 </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r></w:p>` + writerPaginatedTOC +
			`<w:p><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>` + writerPaginatedHeadings,
		"missing target":           strings.Replace(writerPaginatedTOC, `w:anchor="FirstLink"`, `w:anchor="Missing"`, 1) + writerPaginatedHeadings,
		"ambiguous target":         writerPaginatedTOC + strings.Replace(writerPaginatedHeadings, `w:name="_Toc123"`, `w:name="FirstLink"`, 1),
		"external link":            strings.Replace(writerPaginatedTOC, `w:anchor="FirstLink"`, `w:anchor="FirstLink" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" r:id="rId1"`, 1) + writerPaginatedHeadings,
		"locked field":             strings.Replace(writerPaginatedTOC, `w:fldCharType="begin"`, `w:fldCharType="begin" w:fldLock="true"`, 1) + writerPaginatedHeadings,
		"protected source":         writerPaginatedTOC + strings.Replace(writerPaginatedHeadings, `<w:t>Second edited</w:t>`, `<w:t>Second edited</w:t><w:drawing/>`, 1),
		"wrong page target":        strings.Replace(nested, "REF _Toc123", "REF FirstLink", 1) + writerPaginatedHeadings,
		"locked page field":        strings.Replace(nested, `w:dirty="true"`, `w:fldLock="true"`, 1) + writerPaginatedHeadings,
		"unsupported page switch":  strings.Replace(nested, `\h \* MERGEFORMAT`, `\p`, 1) + writerPaginatedHeadings,
		"unknown control property": strings.Replace(nested, `<w:id w:val="-1024"/>`, `<w:lock w:val="sdtLocked"/>`, 1) + writerPaginatedHeadings,
	} {
		t.Run(name, func(t *testing.T) {
			s, path := withDocument(t, bodyXML(content))
			v := mustSnapshot(t, s)
			run := v.Blocks[0].Paragraph.Runs[0]
			for _, block := range v.Blocks {
				for _, candidate := range block.Paragraph.Runs {
					if candidate.Object != nil && candidate.Object.Kind == "toc" {
						run = candidate
						if run.Object.Editable {
							t.Fatal("protected cache was editable")
						}
					}
				}
			}
			before := fileBytes(t, path)
			_, err := s.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{{
				Type: "update_reference", TargetID: run.ID, Reference: &ReferenceEdit{Action: "update_toc"},
			}}}, "human")
			if err == nil || !bytes.Equal(before, fileBytes(t, path)) || mustSnapshot(t, s).Revision != v.Revision {
				t.Fatal("unsafe refresh did not reject atomically")
			}
		})
	}
}

func TestWriterUpdatedIndexRefreshesPointBookmarkLabels(t *testing.T) {
	const anchor = "__RefHeading___Toc25_3760805838"
	const nativeHeading = `<w:p><w:pPr><w:outlineLvl w:val="1"/></w:pPr>
<w:bookmarkStart w:id="2" w:name="__RefHeading___Toc25_3760805838"/><w:bookmarkStart w:id="3" w:name="HeadingText"/>
<w:bookmarkEnd w:id="2"/><w:r><w:rPr/><w:t>Second edited</w:t></w:r><w:bookmarkEnd w:id="3"/></w:p>`
	cache := strings.Replace(writerPaginatedTOC, `w:anchor="_Toc123"`, `w:anchor="`+anchor+`" w:tooltip="Original &amp; tooltip"`, 1)
	firstHeading := writerPaginatedHeadings[:strings.Index(writerPaginatedHeadings, "\n")]
	for _, test := range []struct {
		name, heading string
		editable      bool
	}{
		{"Writer point bookmark with overlapping range", nativeHeading, true},
		{"Writer heading outline from style", strings.Replace(nativeHeading, `<w:outlineLvl w:val="1"/>`, `<w:pStyle w:val="ImportedHeading"/>`, 1), true},
		{"ordinary paragraph", strings.Replace(nativeHeading, `w:val="1"`, `w:val="9"`, 1), false},
		{"point after text", strings.Replace(nativeHeading, "<w:bookmarkStart", `<w:r><w:t>Before</w:t></w:r><w:bookmarkStart`, 1), false},
		{"tracked heading", strings.Replace(nativeHeading, "<w:rPr/>", "<w:rPr><w:rPrChange/></w:rPr>", 1), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			session, path := withDocument(t, bodyXML(cache+firstHeading+test.heading))
			rewritePackage(t, path, func(_ string, data []byte) []byte { return data }, map[string][]byte{
				"word/imported-styles.xml": []byte(`<w:styles xmlns:w="` + wordNS + `"><w:style w:type="paragraph" w:styleId="ImportedHeading"><w:pPr><w:outlineLvl w:val="1"/></w:pPr></w:style></w:styles>`),
				documentRelationships:      []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="rIdStyles" Type="` + officeRelNS + `/styles" Target="imported-styles.xml"/></Relationships>`),
			})
			session, err := Open(context.Background(), path)
			if err != nil {
				t.Fatal(err)
			}
			original := fileBytes(t, path)
			xml := bytes.Clone(session.pkg.document)
			view := mustSnapshot(t, session)
			run := view.Blocks[0].Paragraph.Runs[0]
			if run.Object == nil || run.Object.Editable != test.editable {
				t.Fatalf("unexpected index projection: %#v", run.Object)
			}
			input := ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{{
				Type: "update_reference", TargetID: run.ID, Reference: &ReferenceEdit{Action: "update_toc"},
			}}}
			updated, err := session.Apply(context.Background(), input, "human")
			if !test.editable {
				if err == nil || !bytes.Equal(original, fileBytes(t, path)) || mustSnapshot(t, session).Revision != view.Revision {
					t.Fatalf("unsupported heading update must leave the original and revision intact: %v", err)
				}
				return
			}
			if err != nil || updated.Blocks[0].Paragraph.Runs[0].Object.Text != "Contents\nSecond edited\t4\nFirst & edited\t2" {
				t.Fatalf("failed to update the heading label: %v", err)
			}
			wantXML := bytes.Replace(xml, []byte(">Old second<"), []byte(">Second edited<"), 1)
			wantXML = bytes.Replace(wantXML, []byte(">Old first<"), []byte(">First &amp; edited<"), 1)
			if !bytes.Equal(wantXML, session.pkg.document) {
				t.Fatal("refresh changed a page, tooltip, field, or bookmark")
			}
			historyRestore(t, session, "undo")
			if !bytes.Equal(original, fileBytes(t, path)) {
				t.Fatal("undo failed to restore the original")
			}
		})
	}
}
