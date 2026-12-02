package docx

import (
	"bytes"
	"context"
	"testing"
)

func TestRestartStyleLinkedTerminalChildrenPreservesSourceNumbering(t *testing.T) {
	ctx := context.Background()
	p := func(style, direct, text string) string {
		return `<w:p><w:pPr><w:pStyle w:val="` + style + `"/>` + direct +
			`<w:spacing w:after="60"/></w:pPr><w:r><w:t>` + text + `</w:t></w:r></w:p>`
	}
	_, filename := withDocument(t, bodyXML(
		p("Parent", "", "First parent")+
			p("Child", "", "Initial child")+
			p("Child", "", "Selected child")+
			p("Derived", `<w:numPr><w:ilvl w:val="1"/></w:numPr>`, "Terminal child")+
			p("Parent", "", "Second parent")+
			p("Derived", "", "Unaffected child")))
	styles := []byte(`<w:styles xmlns:w="` + wordNS + `">
<w:style w:type="paragraph" w:styleId="Parent"><w:name w:val="Parent"/><w:pPr><w:numPr><w:numId w:val="1"/></w:numPr></w:pPr></w:style>
<w:style w:type="paragraph" w:styleId="Child"><w:name w:val="Child"/><w:pPr><w:numPr><w:ilvl w:val="1"/><w:numId w:val="1"/></w:numPr></w:pPr></w:style>
<w:style w:type="paragraph" w:styleId="Derived"><w:name w:val="Derived"/><w:basedOn w:val="Child"/></w:style>
</w:styles>`)
	const originalDefinition = `<w:abstractNum w:abstractNumId="0"><w:multiLevelType w:val="multilevel"/>
<w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:pStyle w:val="Parent"/><w:lvlText w:val="%1."/></w:lvl>
<w:lvl w:ilvl="1"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:pStyle w:val="Child"/><w:lvlText w:val="%1.%2."/><w:pPr><w:ind w:left="720" w:hanging="360"/></w:pPr></w:lvl>
</w:abstractNum>`
	const originalInstance = `<w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num>`
	numbering := []byte(`<w:numbering xmlns:w="` + wordNS + `">` + originalDefinition + originalInstance + `</w:numbering>`)
	rels := []byte(`<Relationships xmlns="` + packageRelNS + `">
<Relationship Id="numbering" Type="` + numberingRelationship + `" Target="numbering.xml"/>
<Relationship Id="styles" Type="` + officeRelNS + `/styles" Target="styles.xml"/>
</Relationships>`)
	rewritePackage(t, filename, func(_ string, data []byte) []byte { return data }, map[string][]byte{
		"word/styles.xml": styles, "word/numbering.xml": numbering, "word/_rels/document.xml.rels": rels,
	})
	s, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	before := fileBytes(t, filename)
	origPkg := s.pkg
	v := mustSnapshot(t, s)
	first, last := v.Blocks[2].Paragraph, v.Blocks[3].Paragraph
	if first.CompoundRestart == nil || first.CompoundRestart.ParentNumber != 1 ||
		last.CompoundRestart == nil || !last.CompoundRestart.Terminal {
		t.Fatal("supported style-linked suffix was not offered")
	}
	start := 7
	apply := func(end string) (Snapshot, error) {
		return s.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{{
			Type: "restart_compound_sublevel", TargetID: first.ID, EndTargetID: end, ListStart: &start,
		}}}, "human")
	}
	if _, err := apply(first.ID); err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("non-terminal style-linked selection changed the package")
	}
	saved, err := apply(last.ID)
	if err != nil {
		t.Fatal(err)
	}
	check := func(result Snapshot) {
		t.Helper()
		for i, label := range []string{"1.", "1.1.", "1.7.", "1.8.", "2.", "2.1."} {
			item := result.Blocks[i].Paragraph
			if item.ListLabel != label || (item.List.ID != 1) != (i == 2 || i == 3) {
				t.Fatalf("item %d has label %q and list ID %d", i, item.ListLabel, item.List.ID)
			}
		}
		if result.Blocks[2].Paragraph.StyleID != "Child" || result.Blocks[3].Paragraph.StyleID != "Derived" ||
			*result.Blocks[2].Paragraph.Layout.After != 60 {
			t.Fatal("style-linked restart changed paragraph style or spacing")
		}
	}
	check(saved)
	for _, part := range origPkg.parts {
		name := part.header.Name
		if name != "word/document.xml" && name != "word/numbering.xml" &&
			!bytes.Equal(part.data, s.pkg.partData(name, nil)) {
			t.Fatalf("restart changed unrelated member %s", name)
		}
	}
	data := s.pkg.partData("word/numbering.xml", nil)
	if !bytes.Contains(data, []byte(originalDefinition)) || !bytes.Contains(data, []byte(originalInstance)) ||
		bytes.Count(data, []byte("w:pStyle")) != 2 ||
		bytes.Count(data, []byte(`<w:ind w:left="720" w:hanging="360"/>`)) != 2 {
		t.Fatal("restart changed the source definition or copied its style associations")
	}
	numberRoot, err := parseXML(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range numberRoot.children {
		if n.is("num") && n.attr("numId") != "1" && n.child("lvlOverride") != nil {
			t.Fatal("private style-linked instance used a first-item-only override")
		}
	}
	doc := s.pkg.document
	if !bytes.Contains(doc, []byte(p("Parent", "", "First parent"))) ||
		!bytes.Contains(doc, []byte(p("Derived", "", "Unaffected child"))) {
		t.Fatal("restart rewrote unrelated paragraph XML")
	}
	after := fileBytes(t, filename)
	if _, err := apply(last.ID); err == nil || !bytes.Equal(after, fileBytes(t, filename)) {
		t.Fatal("stale restart changed the package")
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	check(mustSnapshot(t, reopened))
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo did not restore the exact imported file")
	}
}
