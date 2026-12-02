package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestNewListsShareBatchWithStylesAndPreserveUndo(t *testing.T) {
	s, path := withDocument(t, bodyXML(`<w:p><w:r><w:t>first</w:t></w:r></w:p><w:p><w:r><w:t>second</w:t></w:r></w:p>`))
	original := fileBytes(t, path)
	v := mustSnapshot(t, s)
	contents := []ParagraphContent{}
	for i, b := range v.Blocks {
		p := b.Paragraph
		contents = append(contents, ParagraphContent{SourceID: p.ID, Format: &ParagraphFormat{List: &ParagraphList{Key: "newList", Level: i}}, Runs: []RunContent{{SourceID: p.Runs[0].ID, Text: p.Runs[0].Text}}})
	}
	input := paragraphPlan(v, contents...)
	input.Operations = append([]Operation{
		{Type: "define_list", ListDefinition: &ListDefinition{Key: "newList", Kind: "decimal", Start: 3}},
		{Type: "define_style", StyleDefinition: &StyleDefinition{ID: "NewStyle", Name: "새 스타일", Kind: "paragraph"}},
	}, input.Operations...)
	v, err := s.Apply(context.Background(), input, "human")
	if err != nil {
		t.Fatal(err)
	}
	if v.Revision != 2 || len(v.Lists) != 1 || v.Blocks[0].Paragraph.ListLabel != "3." || v.Blocks[1].Paragraph.ListLabel != "1." {
		t.Fatalf("incorrect list preview: %+v", v)
	}
	if v.Blocks[0].Paragraph.List.ID != v.Blocks[1].Paragraph.List.ID {
		t.Fatal("list instance not shared")
	}
	if s.pkg.numberingPath == "" || s.pkg.stylesPath == "" {
		t.Fatal("missing part relationship")
	}
	reopened, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if mustSnapshot(t, reopened).Blocks[0].Paragraph.ListLabel != "3." {
		t.Fatal("numbering lost after reopen")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, path)) {
		t.Fatal("undo changed original package")
	}
}

func TestInvalidListBatchDoesNotWriteDefinitionsOrText(t *testing.T) {
	for _, list := range []ParagraphList{{Key: "unknown"}, {Key: "new", Level: 9}, {ID: 200}, {Key: "new", ID: 1}} {
		s, path := withDocument(t, bodyXML(`<w:p><w:r><w:t>before</w:t></w:r></w:p>`))
		v := mustSnapshot(t, s)
		p := v.Blocks[0].Paragraph
		before := fileBytes(t, path)
		input := paragraphPlan(v, ParagraphContent{SourceID: p.ID, Format: &ParagraphFormat{List: &list}, Runs: []RunContent{{SourceID: p.Runs[0].ID, Text: "after"}}})
		input.Operations = append(input.Operations, Operation{Type: "define_list", ListDefinition: &ListDefinition{Key: "new", Kind: "bullet"}})
		if _, err := s.Apply(context.Background(), input, "human"); err == nil {
			t.Fatal("invalid list accepted", list)
		}
		if !bytes.Equal(before, fileBytes(t, path)) {
			t.Fatal("rejected list changed package")
		}
	}
}

func TestNewListDoesNotReuseDanglingReferences(t *testing.T) {
	s, _ := withDocument(t, bodyXML(`<w:p><w:pPr><w:numPr><w:numId w:val="99"/></w:numPr></w:pPr><w:r><w:t>x</w:t></w:r></w:p>`))
	v := mustSnapshot(t, s)
	v, err := s.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{{Type: "define_list", ListDefinition: &ListDefinition{Key: "new", Kind: "decimal"}}}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Lists) != 1 || v.Lists[0].ID <= 99 || v.Blocks[0].Paragraph.ListLabel != "" {
		t.Fatal("dangling reference unexpectedly became numbered")
	}
	if !strings.Contains(string(s.pkg.document), `w:val="99"`) {
		t.Fatal("existing reference changed")
	}
}

func TestListsPreserveCustomNumberingAndOtherParts(t *testing.T) {
	_, path := withDocument(t, bodyXML(`<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="7"/></w:numPr></w:pPr><w:r><w:t>existing</w:t></w:r></w:p>`))
	numbering := []byte(`<q:numbering xmlns:q="` + wordNS + `"><q:abstractNum q:abstractNumId="5"><q:nsid q:val="AABBCCDD"/><q:lvl q:ilvl="0"><q:start q:val="1"/><q:numFmt q:val="bullet"/><q:lvlText q:val="★"/></q:lvl></q:abstractNum><q:num q:numId="7"><q:abstractNumId q:val="5"/></q:num><q:numIdMacAtCleanup q:val="8"/></q:numbering>`)
	rels := []byte(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="numbering" Type="` + numberingRelationship + `" Target="custom-lists.xml"/></Relationships>`)
	rewritePackage(t, path, func(_ string, b []byte) []byte { return b }, map[string][]byte{"word/custom-lists.xml": numbering, "word/_rels/document.xml.rels": rels, "customXml/keep.xml": []byte("<keep/>")})
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	before := s.pkg
	v := mustSnapshot(t, s)
	if v.Blocks[0].Paragraph.ListLabel != "★" {
		t.Fatal("custom bullet not displayed")
	}
	_, err = s.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{{Type: "define_list", ListDefinition: &ListDefinition{Key: "new", Kind: "decimal", Start: 4, Compound: true}}}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	if s.pkg.numberingPath != "word/custom-lists.xml" {
		t.Fatal("numbering part mapping lost")
	}
	raw := s.pkg.partData(s.pkg.numberingPath, nil)
	for _, name := range []string{"abstractNum", "num", "numIdMacAtCleanup"} {
		oldRoot, _ := parseXML(numbering)
		newRoot, _ := parseXML(raw)
		old, next := oldRoot.child(name), newRoot.child(name)
		if !bytes.Equal(numbering[old.start:old.end], raw[next.start:next.end]) {
			t.Fatal("unrelated numbering changed", name)
		}
	}
	for i, p := range before.parts {
		if p.header.Name != s.pkg.numberingPath && !bytes.Equal(p.data, s.pkg.parts[i].data) {
			t.Fatal("unrelated part changed", p.header.Name)
		}
	}
}

func TestListRemovalOverridesStyleWithoutDiscardingRunProperties(t *testing.T) {
	s, _ := withDocument(t, bodyXML(`<w:p><w:pPr><w:numPr xmlns:k="urn:custom" k:keep="yes"><w:ilvl w:val="2"/><w:numId w:val="7"/></w:numPr><w:spacing w:after="100"/></w:pPr><w:r><w:rPr><w:b/></w:rPr><w:t>x</w:t></w:r></w:p>`))
	v := mustSnapshot(t, s)
	p := v.Blocks[0].Paragraph
	_, err := s.Apply(context.Background(), paragraphPlan(v, ParagraphContent{SourceID: p.ID, Format: &ParagraphFormat{List: &ParagraphList{}}, Runs: []RunContent{{SourceID: p.Runs[0].ID, Text: "x"}}}), "human")
	if err != nil {
		t.Fatal(err)
	}
	root, _ := parseXML(s.pkg.document)
	props := root.child("body").child("p").child("pPr")
	if props.child("numPr").child("numId").attr("val") != "0" || props.child("numPr").child("ilvl") != nil || props.child("spacing").attr("after") != "100" || !strings.Contains(string(s.pkg.document), `k:keep="yes"`) {
		t.Fatal("list removal lost unrelated properties")
	}
}

func TestImportedListLabelsUseEachLevelsNumberFormat(t *testing.T) {
	root, err := parseXML([]byte(`<w:numbering xmlns:w="` + wordNS + `"><w:abstractNum w:abstractNumId="1"><w:lvl w:ilvl="0"><w:start w:val="4"/><w:numFmt w:val="upperRoman"/><w:lvlText w:val="%1."/></w:lvl><w:lvl w:ilvl="1"><w:start w:val="9"/><w:numFmt w:val="lowerRoman"/><w:lvlText w:val="%1.%2."/></w:lvl><w:lvl w:ilvl="2"><w:start w:val="2"/><w:numFmt w:val="lowerRoman"/><w:isLgl/><w:lvlText w:val="%1.%2.%3."/></w:lvl><w:lvl w:ilvl="3"><w:start w:val="1"/><w:numFmt w:val="lowerRoman"/><w:isLgl w:val="0"/><w:lvlText w:val="%1.%4."/></w:lvl></w:abstractNum><w:num w:numId="1"><w:abstractNumId w:val="1"/></w:num></w:numbering>`))
	if err != nil {
		t.Fatal(err)
	}
	blocks := []Block{
		{Paragraph: &Paragraph{List: &ParagraphList{ID: 1, Level: 0}}},
		{Paragraph: &Paragraph{List: &ParagraphList{ID: 1, Level: 1}}},
		{Paragraph: &Paragraph{List: &ParagraphList{ID: 1, Level: 1}}},
		{Paragraph: &Paragraph{List: &ParagraphList{ID: 1, Level: 2}}},
		{Paragraph: &Paragraph{List: &ParagraphList{ID: 1, Level: 3}}},
	}
	catalog := readNumbering(root)
	if metadata := listCatalog(catalog); !metadata[0].Levels[2].Legal || metadata[0].Levels[3].Legal {
		t.Fatal("legal numbering settings not exposed")
	}
	applyListLabels(blocks, catalog)
	for i, want := range []string{"IV.", "IV.ix.", "IV.x.", "4.10.2.", "IV.i."} {
		if got := blocks[i].Paragraph.ListLabel; got != want {
			t.Fatalf("label %d = %q, want %q", i, got, want)
		}
	}
}

func TestImportedListLevelOnlyProjectsKnownHorizontalGeometry(t *testing.T) {
	const geometry = `<w:lvlJc w:val="end"/><w:suff w:val="tab"/><w:pPr><w:tabs><w:tab w:val="num" w:pos="2000"/></w:tabs><w:ind w:start="2400" w:hanging="720"/></w:pPr>`
	read := func(fragment string) *ListLevelLayout {
		n, err := parseXML([]byte(`<w:lvl xmlns:w="` + wordNS + `">` + fragment + `</w:lvl>`))
		if err != nil {
			t.Fatal(err)
		}
		return readListLevel(n).layout
	}
	layout := read(geometry)
	if layout == nil || layout.Left != 2400 || layout.Hanging != 720 || layout.Align != "right" || layout.Suffix != "tab" || layout.Tab == nil || *layout.Tab != 2000 {
		t.Fatalf("incorrect native numbering layout: %+v", layout)
	}
	for _, incompatible := range []string{
		strings.Replace(geometry, `w:hanging="720"`, `w:hangingChars="200" w:hanging="720"`, 1),
		strings.Replace(geometry, `w:val="end"`, `w:val="justify"`, 1),
		strings.Replace(geometry, `w:val="num"`, `w:val="right"`, 1),
		strings.Replace(geometry, `</w:pPr>`, `<w:bidi/></w:pPr>`, 1),
	} {
		if read(incompatible) != nil {
			t.Fatalf("unexpected geometry for unsupported layout %s", incompatible)
		}
	}
	settings, err := parseXML([]byte(`<w:settings xmlns:w="` + wordNS + `"><w:compat><w:doNotUseIndentAsNumberingTabStop/></w:compat></w:settings>`))
	if err != nil {
		t.Fatal(err)
	}
	lists := []ListInfo{{Levels: []ListLevelInfo{{Layout: layout}, {Layout: &ListLevelLayout{Suffix: "space"}}}}}
	omitUnsupportedListTabPreview(lists, settings)
	if lists[0].Levels[0].Layout != nil || lists[0].Levels[1].Layout == nil {
		t.Fatalf("unsupported compatibility option affected the wrong levels: %+v", lists)
	}
}

func TestImportedListRestartsOnlyAtConfiguredLevels(t *testing.T) {
	root, err := parseXML([]byte(`<w:numbering xmlns:w="` + wordNS + `">
		<w:abstractNum w:abstractNumId="1">
			<w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:lvlText w:val="%1."/></w:lvl>
			<w:lvl w:ilvl="1"><w:start w:val="2"/><w:numFmt w:val="decimal"/><w:lvlRestart w:val="0"/><w:lvlText w:val="%2."/></w:lvl>
			<w:lvl w:ilvl="2"><w:start w:val="3"/><w:numFmt w:val="decimal"/><w:lvlRestart w:val="1"/><w:lvlText w:val="%3."/></w:lvl>
		</w:abstractNum>
		<w:num w:numId="1"><w:abstractNumId w:val="1"/>
			<w:lvlOverride w:ilvl="2">
				<w:startOverride w:val="4"/>
				<w:lvl w:ilvl="2"><w:start w:val="3"/><w:numFmt w:val="upperRoman"/><w:lvlRestart w:val="0"/><w:lvlText w:val="%3."/></w:lvl>
			</w:lvlOverride>
		</w:num></w:numbering>`))
	if err != nil {
		t.Fatal(err)
	}
	var blocks []Block
	for _, level := range []int{0, 1, 2, 1, 2, 0, 1, 2} {
		blocks = append(blocks, Block{Paragraph: &Paragraph{List: &ParagraphList{ID: 1, Level: level}}})
	}
	catalog := readNumbering(root)
	applyListLabels(blocks, catalog)
	for i, want := range []string{"1.", "2.", "IV.", "3.", "V.", "2.", "4.", "IV."} {
		if got := blocks[i].Paragraph.ListLabel; got != want {
			t.Fatalf("list label %d = %q, want %q", i, got, want)
		}
	}
}

func TestCreateRomanAndLetterListFormats(t *testing.T) {
	for _, tc := range []struct {
		kind, first, second string
		start, invalid      int
	}{
		{"upperRoman", "IV.", "V.", 4, 4000}, {"lowerRoman", "iv.", "v.", 4, 4000},
		{"upperLetter", "AA.", "BB.", 27, 703}, {"lowerLetter", "aa.", "bb.", 27, 703},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			s, filename := withDocument(t, bodyXML(`<w:p><w:r><w:t>first</w:t></w:r></w:p><w:p><w:r><w:t>second</w:t></w:r></w:p>`))
			v := mustSnapshot(t, s)
			before := fileBytes(t, filename)
			var contents []ParagraphContent
			for _, block := range v.Blocks {
				p := block.Paragraph
				contents = append(contents, ParagraphContent{SourceID: p.ID, Format: &ParagraphFormat{List: &ParagraphList{Key: "letters"}},
					Runs: []RunContent{{SourceID: p.Runs[0].ID, Text: p.Runs[0].Text}}})
			}
			batch := paragraphPlan(v, contents...)
			list := &ListDefinition{Key: "letters", Kind: tc.kind, Start: tc.invalid}
			batch.Operations = append([]Operation{{Type: "define_list", ListDefinition: list}}, batch.Operations...)
			if _, err := s.Apply(context.Background(), batch, "human"); err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
				t.Fatal("out-of-range list start was committed")
			}
			list.Start = tc.start
			if _, err := s.Apply(context.Background(), batch, "human"); err != nil {
				t.Fatal(err)
			}
			reopened, err := Open(context.Background(), filename)
			if err != nil {
				t.Fatal(err)
			}
			saved := mustSnapshot(t, reopened)
			if saved.Blocks[0].Paragraph.ListLabel != tc.first || saved.Blocks[1].Paragraph.ListLabel != tc.second ||
				saved.Lists[0].Levels[0].Kind != tc.kind {
				t.Fatalf("native list definition did not survive reopening: %+v", saved.Lists)
			}
			historyRestore(t, reopened, "undo")
			if !bytes.Equal(before, fileBytes(t, filename)) {
				t.Fatal("undo changed original bytes")
			}
		})
	}
}

func TestCreateCompoundListAndResetChildCounters(t *testing.T) {
	ctx := context.Background()
	levels := []int{0, 1, 2, 1, 0, 1, 2, 8}
	var body strings.Builder
	for range levels {
		body.WriteString(`<w:p><w:r><w:t>Heading</w:t></w:r></w:p>`)
	}
	s, path := withDocument(t, bodyXML(body.String()))
	original := fileBytes(t, path)
	v := mustSnapshot(t, s)
	contents := make([]ParagraphContent, 0, len(levels))
	for i, level := range levels {
		p := v.Blocks[i].Paragraph
		contents = append(contents, ParagraphContent{SourceID: p.ID,
			Format: &ParagraphFormat{List: &ParagraphList{Key: "outline", Level: level}},
			Runs:   []RunContent{{SourceID: p.Runs[0].ID, Text: p.Runs[0].Text}},
		})
	}
	input := paragraphPlan(v, contents...)
	input.Operations = append(input.Operations,
		Operation{Type: "define_list", ListDefinition: &ListDefinition{Key: "outline", Kind: "decimal", Start: 3, Compound: true}})
	next, err := s.Apply(ctx, input, "ai")
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, snapshot := range []Snapshot{next, mustSnapshot(t, reopened)} {
		for i, want := range []string{"3.", "3.1.", "3.1.1.", "3.2.", "4.", "4.1.", "4.1.1.", "4.1.1.1.1.1.1.1.1."} {
			p := snapshot.Blocks[i].Paragraph
			if p.ListLabel != want || p.List.ID != snapshot.Lists[0].ID || p.List.Level != levels[i] {
				t.Fatalf("position %d = %+v, want label %q and level %d", i, p, want, levels[i])
			}
		}
		if snapshot.Lists[0].Levels[8].Text != "%1.%2.%3.%4.%5.%6.%7.%8.%9." {
			t.Fatal("native numbering level omits parent counters")
		}
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, path)) {
		t.Fatal("undo changed the original package")
	}
}

func TestCompoundOptionRejectsBulletAndRestartDefinitions(t *testing.T) {
	for _, definition := range []ListDefinition{
		{Key: "invalid", Kind: "bullet", Compound: true},
		{Key: "invalid", SourceID: 7, Start: 3, Compound: true},
	} {
		ctx := context.Background()
		s, path := withDocument(t, bodyXML(`<w:p><w:r><w:t>Before</w:t></w:r></w:p>`))
		original := fileBytes(t, path)
		v := mustSnapshot(t, s)
		p := v.Blocks[0].Paragraph
		input := paragraphPlan(v, ParagraphContent{SourceID: p.ID, Runs: []RunContent{{SourceID: p.Runs[0].ID, Text: "After"}}})
		input.Operations = append(input.Operations, Operation{Type: "define_list", ListDefinition: &definition})
		if _, err := s.Apply(ctx, input, "ai"); err == nil || !bytes.Equal(original, fileBytes(t, path)) ||
			mustSnapshot(t, s).Revision != v.Revision {
			t.Fatal("invalid compound list batch changed the document")
		}
	}
}

func TestImportedStyleNumberingMergesPartialParagraphReferences(t *testing.T) {
	ctx := context.Background()
	paragraph := func(style, direct, text string) string {
		return `<w:p><w:pPr><w:pStyle w:val="` + style + `"/>` + direct + `</w:pPr><w:r><w:t>` + text + `</w:t></w:r></w:p>`
	}
	_, filename := withDocument(t, bodyXML(
		paragraph("Base", "", "Parent")+
			paragraph("Derived", `<w:numPr><w:ilvl w:val="1"/></w:numPr>`, "Direct level only")+
			paragraph("Child", `<w:numPr><w:numId w:val="1"/></w:numPr>`, "Direct instance only")+
			paragraph("Child", `<w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr>`, "Explicit level zero")+
			paragraph("Child", `<w:numPr><w:numId w:val="0"/></w:numPr>`, "Cancelled")+
			paragraph("Unnumbered", `<w:numPr><w:ilvl w:val="1"/></w:numPr>`, "No numbering instance")+
			paragraph("Child", "", "Child restarts")))
	styles := []byte(`<w:styles xmlns:w="` + wordNS + `">
<w:style w:type="paragraph" w:styleId="Base"><w:name w:val="Base"/><w:pPr><w:numPr><w:numId w:val="1"/></w:numPr></w:pPr></w:style>
<w:style w:type="paragraph" w:styleId="Derived"><w:name w:val="Derived"/><w:basedOn w:val="Base"/></w:style>
<w:style w:type="paragraph" w:styleId="Child"><w:name w:val="Child"/><w:basedOn w:val="Derived"/><w:pPr><w:numPr><w:ilvl w:val="1"/></w:numPr></w:pPr></w:style>
<w:style w:type="paragraph" w:styleId="Unnumbered"><w:name w:val="Unnumbered"/></w:style>
</w:styles>`)
	numbering := []byte(`<w:numbering xmlns:w="` + wordNS + `"><w:abstractNum w:abstractNumId="0">
<w:multiLevelType w:val="multilevel"/>
<w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:pStyle w:val="Base"/><w:lvlText w:val="%1."/></w:lvl>
<w:lvl w:ilvl="1"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:pStyle w:val="Child"/><w:lvlText w:val="%1.%2."/></w:lvl>
</w:abstractNum><w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num></w:numbering>`)
	rels := []byte(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="numbering" Type="` + numberingRelationship + `" Target="numbering.xml"/>
<Relationship Id="styles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`)
	rewritePackage(t, filename, func(_ string, data []byte) []byte { return data }, map[string][]byte{
		"word/styles.xml": styles, "word/numbering.xml": numbering, "word/_rels/document.xml.rels": rels,
	})
	session, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	before := fileBytes(t, filename)
	original := session.pkg
	assertLabels := func(s Snapshot) {
		t.Helper()
		for i, label := range []string{"1.", "1.1.", "1.2.", "2.", "", "", "2.1."} {
			p := s.Blocks[i].Paragraph
			if p.ListLabel != label {
				t.Fatalf("paragraph %d label = %q, want %q", i, p.ListLabel, label)
			}
		}
		if cancelled, unnumbered := s.Blocks[4].Paragraph, s.Blocks[5].Paragraph; cancelled.List == nil ||
			cancelled.List.ID != 0 || cancelled.List.Level != 0 || unnumbered.List != nil {
			t.Fatal("partial reference overrode explicit cancellation or invented a list")
		}
	}
	current := mustSnapshot(t, session)
	assertLabels(current)
	target := current.Blocks[1].Paragraph.Runs[0]
	saved, err := session.Apply(ctx, ApplyInput{SessionID: current.ID, BaseRevision: current.Revision,
		Operations: []Operation{{Type: "replace_run_text", TargetID: target.ID, Text: "Edited child", ExpectedText: target.Text}},
	}, "human")
	if err != nil {
		t.Fatal(err)
	}
	assertLabels(saved)
	for _, part := range original.parts {
		if name := part.header.Name; name != "word/document.xml" && !bytes.Equal(part.data, session.pkg.partData(name, nil)) {
			t.Fatalf("text edit changed part %s", name)
		}
	}
	doc := session.pkg.document
	if !strings.Contains(string(doc), `<w:numPr><w:ilvl w:val="1"/></w:numPr>`) {
		t.Fatal("text edit flattened the partial numbering reference")
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	assertLabels(mustSnapshot(t, reopened))
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo did not restore original imported list bytes")
	}
}
