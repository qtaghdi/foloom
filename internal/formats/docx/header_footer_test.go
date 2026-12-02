package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func headerSlot(t *testing.T, s Snapshot, index int, kind, variant string) HeaderFooterInfo {
	t.Helper()
	for _, info := range s.Sections[index].HeaderFooters {
		if info.Kind == kind && info.Variant == variant {
			return info
		}
	}
	t.Fatal("missing header/footer slot")
	return HeaderFooterInfo{}
}
func headerBatch(s Snapshot, index int, updates ...HeaderFooterUpdate) ApplyInput {
	return ApplyInput{SessionID: s.ID, BaseRevision: s.Revision, Operations: []Operation{{Type: "update_section", SectionID: s.Sections[index].ID, Section: &SectionFormat{HeaderFooters: updates}}}}
}
func headerDocument(t *testing.T) (*Session, string) {
	return withDocument(t, bodyXML(`<w:p><w:pPr><w:sectPr><w:pgSz w:w="11906" w:h="16838"/></w:sectPr></w:pPr><w:r><w:t>first</w:t></w:r></w:p><w:p><w:r><w:t>second</w:t></w:r></w:p><w:sectPr><w:pgSz w:w="11906" w:h="16838"/></w:sectPr>`))
}

func TestHeadersUseIndependentPartsAndPreservePreviousLinks(t *testing.T) {
	ctx := context.Background()
	s, path := headerDocument(t)
	v := mustSnapshot(t, s)
	original := fileBytes(t, path)
	title, footer, own := "머리글\n다음 줄", "바닥글", "두 번째 전용"
	first := true
	input := headerBatch(v, 0, HeaderFooterUpdate{Kind: "header", Variant: "default", Text: &title}, HeaderFooterUpdate{Kind: "footer", Variant: "first", Text: &footer})
	input.Operations[0].Section.FirstPage = &first
	input.Operations = append(input.Operations, Operation{Type: "define_style", StyleDefinition: &StyleDefinition{ID: "NewHeading", Name: "heading", Kind: "paragraph"}})
	v, err := s.Apply(ctx, input, "human")
	if err != nil {
		t.Fatal(err)
	}
	if headerSlot(t, v, 0, "header", "default").Text != title || !headerSlot(t, v, 1, "header", "default").Linked || headerSlot(t, v, 1, "header", "default").SourceSectionID != v.Sections[0].ID || !v.Sections[0].FirstPage {
		t.Fatalf("header metadata %+v", v.Sections)
	}
	raw := s.pkg.partData(s.pkg.stylesPath, nil)
	if !strings.Contains(string(raw), "NewHeading") {
		t.Fatal("same-batch style relationship lost")
	}
	preserved := map[string][]byte{}
	for _, part := range s.pkg.parts {
		if strings.Contains(part.header.Name, "header") || strings.Contains(part.header.Name, "footer") {
			preserved[part.header.Name] = append([]byte(nil), part.data...)
		}
	}
	v, err = s.Apply(ctx, headerBatch(v, 1, HeaderFooterUpdate{Kind: "header", Variant: "default", Text: &own}), "human")
	if err != nil {
		t.Fatal(err)
	}
	if headerSlot(t, v, 0, "header", "default").Text != title || headerSlot(t, v, 1, "header", "default").Text != own || headerSlot(t, v, 1, "header", "default").Linked {
		t.Fatal("header edit leaked between sections")
	}
	for name, data := range preserved {
		if !bytes.Equal(data, s.pkg.partData(name, nil)) {
			t.Fatal("shared original part was overwritten")
		}
	}
	v, err = s.Apply(ctx, headerBatch(v, 1, HeaderFooterUpdate{Kind: "header", Variant: "default", LinkPrevious: true}), "human")
	if err != nil {
		t.Fatal(err)
	}
	if !headerSlot(t, v, 1, "header", "default").Linked || headerSlot(t, v, 1, "header", "default").SourceSectionID != v.Sections[0].ID {
		t.Fatal("previous link not restored")
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if !headerSlot(t, mustSnapshot(t, reopened), 1, "header", "default").Linked {
		t.Fatal("link lost on reopen")
	}
	for i := 0; i < 3; i++ {
		historyRestore(t, reopened, "undo")
	}
	if !bytes.Equal(original, fileBytes(t, path)) {
		t.Fatal("header undo did not restore exact package")
	}
}

func TestInvalidHeaderUpdatesAreAtomic(t *testing.T) {
	text := "safe"
	for _, update := range []HeaderFooterUpdate{{Kind: "invalid", Variant: "default", Text: &text}, {Kind: "header", Variant: "bad", Text: &text}, {Kind: "header", Variant: "default"}, {Kind: "header", Variant: "default", LinkPrevious: true}, {Kind: "header", Variant: "default", LinkPrevious: true, Text: &text}} {
		s, path := headerDocument(t)
		v := mustSnapshot(t, s)
		before := fileBytes(t, path)
		_, err := s.Apply(context.Background(), headerBatch(v, 0, update), "human")
		if err == nil || !bytes.Equal(before, fileBytes(t, path)) {
			t.Fatalf("invalid header mutated: %+v", update)
		}
	}
}

func TestFormattedInheritedHeaderIsProtected(t *testing.T) {
	s, path := headerDocument(t)
	v := mustSnapshot(t, s)
	text := "original"
	v, err := s.Apply(context.Background(), headerBatch(v, 0, HeaderFooterUpdate{Kind: "header", Variant: "default", Text: &text}), "human")
	if err != nil {
		t.Fatal(err)
	}
	rewritePackage(t, path, func(name string, data []byte) []byte {
		if strings.HasPrefix(name, "word/header") {
			return bytes.Replace(data, []byte(`<w:r>`), []byte(`<w:r><w:rPr><w:b/></w:rPr>`), 1)
		}
		return data
	}, nil)
	s, err = Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	v = mustSnapshot(t, s)
	before := fileBytes(t, path)
	if headerSlot(t, v, 1, "header", "default").Editable {
		t.Fatal("formatted inherited header marked editable")
	}
	_, err = s.Apply(context.Background(), headerBatch(v, 1, HeaderFooterUpdate{Kind: "header", Variant: "default", Text: &text}), "human")
	if err == nil || !bytes.Equal(before, fileBytes(t, path)) {
		t.Fatal("protected inherited header flattened")
	}
}

func TestWriterNumberedFooterProjectsWithoutGrantingWrites(t *testing.T) {
	const lead = `<w:ftr xmlns:w="` + wordNS + `" xmlns:mc="` + markupCompatNS + `" xmlns:w15="` + wordRepeatNS + `" mc:Ignorable="w15">`
	const properties = `<w:pPr><w:pStyle w:val="Normal"/><w:rPr/></w:pPr>`
	field := func(instruction, result string) string {
		return `<w:r><w:rPr/><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:rPr/><w:instrText xml:space="preserve"> ` +
			instruction + ` </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>` +
			result + `</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r>`
	}
	native := lead + "<w:p>" + properties + "<w:r><w:rPr/><w:t>Imported footer</w:t></w:r></w:p><w:p>" +
		properties + field("PAGE", "3") + `<w:r><w:t xml:space="preserve"> </w:t></w:r><w:r><w:t xml:space="preserve">/ </w:t></w:r>` +
		field("NUMPAGES", "5") + "</w:p></w:ftr>"
	ctx := context.Background()
	s, filename := headerDocument(t)
	text := "original"
	_, err := s.Apply(ctx, headerBatch(mustSnapshot(t, s), 0, HeaderFooterUpdate{Kind: "footer", Variant: "default", Text: &text}), "human")
	if err != nil {
		t.Fatal(err)
	}
	rewritePackage(t, filename, func(name string, data []byte) []byte {
		if strings.HasPrefix(name, "word/footer") {
			return []byte(native)
		}
		return data
	}, nil)
	s, err = Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	view := mustSnapshot(t, s)
	first, next := headerSlot(t, view, 0, "footer", "default"), headerSlot(t, view, 1, "footer", "default")
	if first.Text != "Imported footer" || first.Editable || !first.CompactPageNumbers ||
		!first.PageNumber || !first.TotalPages || next.Editable || !next.Linked || !next.CompactPageNumbers {
		t.Fatalf("unexpected projection or inherited footer: %+v, %+v", first, next)
	}
	before := fileBytes(t, filename)
	if _, err := s.Apply(ctx, headerBatch(view, 0, HeaderFooterUpdate{Kind: "footer", Variant: "default", Text: &text}), "human"); err == nil ||
		!bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("native field preview granted a write")
	}
	for name, invalid := range map[string]string{
		"locked field":  strings.Replace(native, `w:fldCharType="begin"`, `w:fldCharType="begin" w:fldLock="1"`, 1),
		"opaque field":  strings.Replace(native, " PAGE ", " UNKNOWN ", 1),
		"broken marker": strings.Replace(native, `w:fldCharType="separate"`, `w:fldCharType="end"`, 1),
		"opaque root":   strings.Replace(native, `mc:Ignorable="w15"`, `mc:ProcessContent="w15"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if got := plainHeader([]byte(invalid), "footer"); got != (headerFooterContent{}) {
				t.Fatalf("unsupported native footer was accepted: %+v", got)
			}
		})
	}
}

func TestPageNumberFieldPersistsAndRespectsSectionLinks(t *testing.T) {
	ctx := context.Background()
	s, filename := headerDocument(t)
	before := fileBytes(t, filename)
	initial := mustSnapshot(t, s)
	yes, no := true, false
	text := "Page marker"
	created, err := s.Apply(ctx, headerBatch(initial, 0, HeaderFooterUpdate{Kind: "footer", Variant: "default", Text: &text, PageNumber: &yes}), "human")
	if err != nil {
		t.Fatal(err)
	}
	firstFooter := headerSlot(t, created, 0, "footer", "default")
	secondFooter := headerSlot(t, created, 1, "footer", "default")
	if !firstFooter.PageNumber || firstFooter.Text != text || !secondFooter.PageNumber || !secondFooter.Linked {
		t.Fatal("field or inherited footer not exposed")
	}
	root, err := parseXML(s.pkg.document)
	if err != nil {
		t.Fatal(err)
	}
	section := inspectSections(root, created.ID, created.Revision)[0]
	ref, err := headerReference(section.props, "footer", "default")
	if err != nil {
		t.Fatal(err)
	}
	part := s.pkg.relatedPart(attribute(ref, officeRelNS, "id"), "footer", nil)
	originalFooter := bytes.Clone(s.pkg.partData(part, nil))
	if !bytes.Contains(originalFooter, []byte(`w:instr="PAGE"`)) {
		t.Fatal("PAGE field missing from saved footer")
	}
	text = "Revised text"
	retained, err := s.Apply(ctx, headerBatch(created, 0, HeaderFooterUpdate{Kind: "footer", Variant: "default", Text: &text}), "human")
	if err != nil || !headerSlot(t, retained, 0, "footer", "default").PageNumber {
		t.Fatal("existing text edit cleared page number", err)
	}
	removed, err := s.Apply(ctx, headerBatch(retained, 0, HeaderFooterUpdate{Kind: "footer", Variant: "default", Text: &text, PageNumber: &no}), "human")
	if err != nil || headerSlot(t, removed, 0, "footer", "default").PageNumber ||
		!bytes.Equal(originalFooter, s.pkg.partData(part, nil)) {
		t.Fatal("removing field changed a previously shared part", err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	if headerSlot(t, mustSnapshot(t, reopened), 0, "footer", "default").PageNumber {
		t.Fatal("removal did not survive reopen")
	}
	for range 3 {
		historyRestore(t, reopened, "undo")
	}
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo changed original file")
	}
}

func TestTotalPageFieldKeepsPageNumberAndSectionLinks(t *testing.T) {
	ctx := context.Background()
	s, filename := headerDocument(t)
	before := fileBytes(t, filename)
	v := mustSnapshot(t, s)
	yes, no := true, false
	text := "Footer"
	both, err := s.Apply(ctx, headerBatch(v, 0, HeaderFooterUpdate{
		Kind: "footer", Variant: "default", Text: &text, PageNumber: &yes, TotalPages: &yes,
	}), "human")
	if err != nil {
		t.Fatal(err)
	}
	for index := range 2 {
		slot := headerSlot(t, both, index, "footer", "default")
		if !slot.PageNumber || !slot.TotalPages || !slot.Editable || slot.Linked != (index > 0) {
			t.Fatalf("section %d lost a field or link: %+v", index, slot)
		}
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	view := mustSnapshot(t, reopened)
	if first := headerSlot(t, view, 0, "footer", "default"); first.Text != text || !first.TotalPages {
		t.Fatal("page count field did not survive reopen")
	}
	withoutCount, err := reopened.Apply(ctx, headerBatch(view, 0, HeaderFooterUpdate{
		Kind: "footer", Variant: "default", Text: &text, TotalPages: &no,
	}), "human")
	if err != nil {
		t.Fatal(err)
	}
	if slot := headerSlot(t, withoutCount, 0, "footer", "default"); !slot.PageNumber || slot.TotalPages {
		t.Fatal("removing the total affected the independent PAGE field")
	}
	historyRestore(t, reopened, "undo")
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo did not restore the original document")
	}
}

func TestCompactPageNumbersPersistAndInherit(t *testing.T) {
	ctx := context.Background()
	s, filename := headerDocument(t)
	start := mustSnapshot(t, s)
	original := fileBytes(t, filename)
	yes, no := true, false
	footer := HeaderFooterUpdate{Kind: "footer", Variant: "default"}
	text := "Footer"
	footer.Text, footer.CompactPageNumbers = &text, &yes
	if _, err := s.Apply(ctx, headerBatch(start, 0, footer), "human"); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("combining missing fields changed the document")
	}
	footer.PageNumber, footer.TotalPages = &yes, &yes
	compact, err := s.Apply(ctx, headerBatch(start, 0, footer), "human")
	if err != nil {
		t.Fatal(err)
	}
	for index := range 2 {
		slot := headerSlot(t, compact, index, "footer", "default")
		if !slot.CompactPageNumbers || !slot.PageNumber || !slot.TotalPages || !slot.Editable || slot.Linked != (index > 0) {
			t.Fatalf("unexpected compact footer for section %d: %+v", index, slot)
		}
	}
	root, err := parseXML(s.pkg.document)
	if err != nil {
		t.Fatal(err)
	}
	props := inspectSections(root, compact.ID, compact.Revision)[0].props
	ref, err := headerReference(props, "footer", "default")
	if err != nil {
		t.Fatal(err)
	}
	part := s.pkg.relatedPart(attribute(ref, officeRelNS, "id"), "footer", nil)
	foot, err := parseXML(s.pkg.partData(part, nil))
	if err != nil || len(foot.children) != 2 || !compactHeaderFields(foot.children[1].children) {
		t.Fatal("native fields are missing from the same footer paragraph", err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	compact = mustSnapshot(t, reopened)
	secondText := "Independent footer"
	independent, err := reopened.Apply(ctx, headerBatch(compact, 1, HeaderFooterUpdate{Kind: "footer", Variant: "default", Text: &secondText}), "human")
	if err != nil {
		t.Fatal(err)
	}
	if slot := headerSlot(t, independent, 1, "footer", "default"); slot.Linked || !slot.CompactPageNumbers || slot.Text != secondText {
		t.Fatalf("breaking the link lost the inherited compact layout: %+v", slot)
	}
	separate, err := reopened.Apply(ctx, headerBatch(independent, 0, HeaderFooterUpdate{
		Kind: "footer", Variant: "default", Text: &text, CompactPageNumbers: &no,
	}), "human")
	if err != nil {
		t.Fatal(err)
	}
	if slot := headerSlot(t, separate, 0, "footer", "default"); slot.CompactPageNumbers || !slot.PageNumber || !slot.TotalPages {
		t.Fatalf("switching to separate lines removed a field: %+v", slot)
	}
	if slot := headerSlot(t, separate, 1, "footer", "default"); !slot.CompactPageNumbers {
		t.Fatal("switching the first section changed the independent second section")
	}
	for range 3 {
		historyRestore(t, reopened, "undo")
	}
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo did not restore the exact source file")
	}
}

func TestCompactPageNumbersProtectOtherInlineFields(t *testing.T) {
	raw := `<w:ftr xmlns:w="` + wordNS + `"><w:p>` + headerPageFieldXML("PAGE") +
		`<w:r><w:t> of </w:t></w:r>` + headerPageFieldXML("NUMPAGES") + `</w:p></w:ftr>`
	if content := plainHeader([]byte(raw), "footer"); content.editable || content.compactPageNumbers {
		t.Fatal("a different inline layout should remain protected")
	}
}
