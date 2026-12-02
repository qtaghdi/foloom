package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestTabStopsAndCharactersRoundTrip(t *testing.T) {
	s, path := withDocument(t, bodyXML(`<w:p><w:pPr><w:tabs xmlns:c="urn:custom"><w:tab w:val="left" w:pos="720" c:keep="yes"/><w:tab w:val="right" w:pos="1440"/></w:tabs></w:pPr><w:r><w:t>A</w:t><w:tab/><w:t>B</w:t></w:r></w:p>`))
	original := fileBytes(t, path)
	v := mustSnapshot(t, s)
	p := v.Blocks[0].Paragraph
	if !p.StructureEditable || p.Runs[0].Text != "A\tB" || len(p.Layout.Tabs) != 2 {
		t.Fatalf("tab inspection: %+v", p)
	}
	next, err := s.Apply(context.Background(), paragraphPlan(v, ParagraphContent{SourceID: p.ID, Format: &ParagraphFormat{Tabs: []TabStop{{Position: 720, Align: "decimal", Leader: "dot"}, {Position: 1440, Align: "clear"}, {Position: 2160, Align: "center"}}}, Runs: []RunContent{{SourceID: p.Runs[0].ID, Text: "A\t12.34\nC\tD"}}}), "human")
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Blocks[0].Paragraph.Layout.Tabs) != 2 || next.Blocks[0].Paragraph.Layout.Tabs[0].Align != "decimal" {
		t.Fatal("effective stops mismatch")
	}
	data := string(s.pkg.document)
	for _, want := range []string{`c:keep="yes"`, `val="clear"`, `<dw:tab `, `<dw:br `} {
		if !strings.Contains(data, want) {
			t.Fatalf("missing %s in %s", want, data)
		}
	}
	reopened, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	p = mustSnapshot(t, reopened).Blocks[0].Paragraph
	if p.Runs[0].Text != "A\t12.34\nC\tD" || !p.StructureEditable {
		t.Fatalf("reopen %+v", p)
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, path)) {
		t.Fatal("undo changed original")
	}
}

func TestInvalidTabStopsAreAtomic(t *testing.T) {
	for _, stops := range [][]TabStop{{{Position: -1, Align: "left"}}, {{Position: 28801, Align: "left"}}, {{Position: 720, Align: "bad"}}, {{Position: 720, Align: "left", Leader: "bad"}}, {{Position: 720, Align: "clear", Leader: "dot"}}, {{Position: 720, Align: "left"}, {Position: 720, Align: "right"}}} {
		s, path := withDocument(t, bodyXML(`<w:p><w:r><w:t>hello</w:t></w:r></w:p>`))
		v := mustSnapshot(t, s)
		p := v.Blocks[0].Paragraph
		before := fileBytes(t, path)
		_, err := s.Apply(context.Background(), paragraphPlan(v, ParagraphContent{SourceID: p.ID, Format: &ParagraphFormat{Tabs: stops}, Runs: []RunContent{{SourceID: p.Runs[0].ID, Text: "changed"}}}), "human")
		if err == nil || !bytes.Equal(before, fileBytes(t, path)) || mustSnapshot(t, s).Revision != v.Revision {
			t.Fatalf("invalid tabs mutated: %+v", stops)
		}
	}
}

func TestStyleTabStopsPreserveUntouchedPartsAndDirectOverrides(t *testing.T) {
	ctx := context.Background()
	const start = `<w:p><w:pPr><w:pStyle w:val="Derived"/>`
	const run = `<w:r><w:t>Label</w:t><w:tab/><w:t>Value</w:t></w:r></w:p>`
	_, filename := withDocument(t, bodyXML(start+`</w:pPr>`+run+
		start+`<w:tabs><w:tab w:pos="1440" w:val="right"/></w:tabs></w:pPr>`+run))
	styles := []byte(`<w:styles xmlns:w="` + wordNS + `" xmlns:x="urn:local">
<w:style w:type="paragraph" w:styleId="Base"><w:name w:val="Base"/><w:pPr><w:tabs><w:tab w:pos="720" w:val="left" w:leader="dot" x:note="keep"/><w:tab w:pos="1440" w:val="center"/></w:tabs></w:pPr></w:style>
<w:style w:type="paragraph" w:styleId="Derived"><w:name w:val="Derived"/><w:basedOn w:val="Base"/><w:pPr><w:tabs><w:tab w:pos="720" w:val="clear"/></w:tabs></w:pPr></w:style></w:styles>`)
	rels := []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="styles" Type="` + officeRelNS + `/styles" Target="styles.xml"/></Relationships>`)
	rewritePackage(t, filename, func(_ string, data []byte) []byte { return data }, map[string][]byte{
		"word/styles.xml": styles, documentRelationships: rels,
	})
	s, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	before, original := mustSnapshot(t, s), fileBytes(t, filename)
	initial := s.pkg
	if len(before.Styles) != 2 || before.Styles[1].Paragraph.Tabs[0].Align != "clear" ||
		before.Blocks[0].Paragraph.Layout.Tabs[0].Align != "center" || before.Blocks[1].Paragraph.Layout.Tabs[0].Align != "right" {
		t.Fatal("definition stops and calculated stops should be independent")
	}
	operation := Operation{Type: "define_style", StyleDefinition: &StyleDefinition{ID: "Base", Kind: "paragraph", Paragraph: &ParagraphFormat{Tabs: []TabStop{
		{Position: 1440, Align: "decimal", Leader: "dot"}, {Position: 2160, Align: "left", Leader: "hyphen"},
	}}}}
	apply := func(op Operation) (Snapshot, error) {
		return s.Apply(ctx, ApplyInput{SessionID: before.ID, BaseRevision: before.Revision, Operations: []Operation{op}}, "human")
	}
	invalid := operation
	definition := *invalid.StyleDefinition
	invalid.StyleDefinition = &definition
	definition.Paragraph = &ParagraphFormat{Tabs: []TabStop{{Position: 1440, Align: "decimal"}, {Position: 1440, Align: "center"}}}
	if _, err := apply(invalid); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("invalid style tab mutation succeeded")
	}
	after, err := apply(operation)
	if err != nil {
		t.Fatal(err)
	}
	if tabs := after.Blocks[0].Paragraph.Layout.Tabs; len(tabs) != 2 || tabs[0].Align != "decimal" || tabs[0].Leader != "dot" || tabs[1].Position != 2160 {
		t.Fatal("style tab update did not propagate through inheritance", tabs)
	}
	if tabs := after.Blocks[1].Paragraph.Layout.Tabs; len(tabs) != 2 || tabs[0].Align != "right" || tabs[1].Position != 2160 {
		t.Fatal("style update overrode a direct paragraph tab", tabs)
	}
	if !bytes.Contains(s.pkg.styleData(), []byte(`<w:tab w:pos="720" w:val="left" w:leader="dot" x:note="keep"/>`)) {
		t.Fatal("unchanged style stop lost original attributes")
	}
	for _, part := range initial.parts {
		if part.header.Name != "word/styles.xml" && !bytes.Equal(part.data, s.pkg.partData(part.header.Name, nil)) {
			t.Fatal("unrelated part changed", part.header.Name)
		}
	}
	if _, err := apply(operation); err == nil {
		t.Fatal("stale style tab mutation accepted")
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustSnapshot(t, reopened); got.Styles[0].Paragraph.Tabs[2].Position != 2160 || got.Styles[1].Paragraph.Tabs[0].Align != "clear" {
		t.Fatal("style tabs and clear tombstones must survive reload")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo did not restore original bytes")
	}
}

func TestRunReplacementWritesTabElements(t *testing.T) {
	s, path := createTest(t)
	v := mustSnapshot(t, s)
	_, err := s.Apply(context.Background(), batch(v, "replace_run_text", v.Blocks[0].Paragraph.Runs[0], "left\tright\nend"), "human")
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if mustSnapshot(t, reopened).Blocks[0].Paragraph.Runs[0].Text != "left\tright\nend" {
		t.Fatal("tab was not preserved")
	}
	if !strings.Contains(string(s.pkg.document), `<dw:tab `) {
		t.Fatal("tab stored as literal text")
	}
}

func TestImportedTabRunReplacesCompleteText(t *testing.T) {
	for _, test := range []struct {
		name, markup, before, after string
		cell                        bool
	}{
		{"body around tab", `<w:t>left</w:t><w:tab/><w:t>right</w:t>`, "left\tright", "new\ttail", false},
		{"cell with tabs and line break", `<w:t>left</w:t><w:tab/><w:tab/><w:t>right</w:t><w:br/><w:t>end</w:t>`, "left\t\tright\nend", "left\t\tright\nnew", true},
		{"tab only", `<w:tab/>`, "\t", "\ttext", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			paragraph := `<w:p><w:r><w:rPr><w:b/></w:rPr>` + test.markup + `</w:r><w:r><w:t>untouched</w:t></w:r></w:p>`
			operation := "replace_run_text"
			targetParagraph := func(snapshot Snapshot) Paragraph { return *snapshot.Blocks[0].Paragraph }
			if test.cell {
				paragraph = `<w:tbl><w:tr><w:tc>` + paragraph + `</w:tc></w:tr></w:tbl>`
				operation = "replace_cell_text"
				targetParagraph = func(snapshot Snapshot) Paragraph { return snapshot.Blocks[0].Rows[0].Cells[0].Paragraphs[0] }
			}
			session, path := withDocument(t, bodyXML(paragraph))
			original := fileBytes(t, path)
			snapshot := mustSnapshot(t, session)
			run := targetParagraph(snapshot).Runs[0]
			if run.Text != test.before || !run.Editable {
				t.Fatalf("wrong imported run: %+v", run)
			}
			updated, err := session.Apply(context.Background(), batch(snapshot, operation, run, test.after), "human")
			if err != nil {
				t.Fatal(err)
			}
			assertRuns := func(snapshot Snapshot) {
				t.Helper()
				runs := targetParagraph(snapshot).Runs
				if len(runs) != 2 || runs[0].Text != test.after || !runs[0].Bold || runs[1].Text != "untouched" {
					t.Fatalf("tab replacement changed unrelated content: %+v", runs)
				}
			}
			assertRuns(updated)
			reopened, err := Open(context.Background(), path)
			if err != nil {
				t.Fatal(err)
			}
			assertRuns(mustSnapshot(t, reopened))
			if strings.Count(string(reopened.pkg.document), "<dw:tab ") != strings.Count(test.after, "\t") {
				t.Fatal("native tab was duplicated or lost")
			}
			historyRestore(t, reopened, "undo")
			if !bytes.Equal(original, fileBytes(t, path)) {
				t.Fatal("undo changed the original document")
			}
		})
	}
}

func TestDefaultTabStopFromRelatedSettingsSurvivesTextSave(t *testing.T) {
	ctx := context.Background()
	_, filename := withDocument(t, bodyXML(`<w:p><w:r><w:t>first</w:t><w:tab/><w:t>next</w:t></w:r></w:p>`))
	const settingsFile = "word/options.xml"
	settings := []byte(`<w:settings xmlns:w="` + wordNS + `"><w:defaultTabStop w:val="360"/><!-- preserve --></w:settings>`)
	relationships := []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="options" Type="` + officeRelNS + `/settings" Target="options.xml"/></Relationships>`)
	rewritePackage(t, filename, func(_ string, data []byte) []byte { return data }, map[string][]byte{
		documentRelationships: relationships,
		settingsFile:          settings,
	})
	s, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	before := mustSnapshot(t, s)
	if before.DefaultTabStop == nil || *before.DefaultTabStop != 360 {
		t.Fatalf("custom tab interval not loaded: %v", before.DefaultTabStop)
	}
	run := before.Blocks[0].Paragraph.Runs[0]
	_, err = s.Apply(ctx, batch(before, "replace_run_text", run, "updated\tnext"), "human")
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	after := mustSnapshot(t, reopened)
	if after.DefaultTabStop == nil || *after.DefaultTabStop != 360 || !bytes.Equal(settings, reopened.pkg.partData(settingsFile, nil)) {
		t.Fatal("text save changed the default tab interval or its source")
	}
}

func TestUpdateDefaultTabStop(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings string
	}{
		{name: "create"},
		{name: "insert in order", settings: `<w:zoom w:percent="100"/><!-- keep --><w:autoHyphenation/>`},
		{name: "replace", settings: `<w:defaultTabStop w:val="360"/><!-- keep --><w:compat/>`},
		{name: "duplicate", settings: `<w:defaultTabStop w:val="360"/><w:defaultTabStop w:val="720"/>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			s, filename := withDocument(t, bodyXML(`<w:p><w:pPr><w:tabs><w:tab w:val="left" w:pos="1080"/></w:tabs></w:pPr><w:r><w:tab/><w:t>next</w:t></w:r></w:p>`))
			if tc.settings != "" {
				rewritePackage(t, filename, func(_ string, data []byte) []byte { return data }, map[string][]byte{
					documentRelationships: []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="custom" Type="` + officeRelNS + `/settings" Target="options.xml"/></Relationships>`),
					"word/options.xml":    []byte(`<w:settings xmlns:w="` + wordNS + `">` + tc.settings + `</w:settings>`),
				})
				var err error
				s, err = Open(ctx, filename)
				if err != nil {
					t.Fatal(err)
				}
			}
			original, document := fileBytes(t, filename), bytes.Clone(s.pkg.document)
			before := mustSnapshot(t, s)
			input := ApplyInput{SessionID: before.ID, BaseRevision: before.Revision}
			invalid, desired := 0, 480
			for _, ops := range [][]Operation{
				{{Type: "update_default_tab_stop", DefaultTabStop: &invalid}},
				{{Type: "update_default_tab_stop", DefaultTabStop: &desired, TargetID: "unexpected"}},
				{{Type: "update_default_tab_stop", DefaultTabStop: &desired}, {Type: "update_default_tab_stop", DefaultTabStop: &desired}},
			} {
				input.Operations = ops
				if _, err := s.Apply(ctx, input, "human"); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
					t.Fatal("invalid settings operation changed the package")
				}
			}
			input.Operations = []Operation{{Type: "update_default_tab_stop", DefaultTabStop: &desired}}
			after, err := s.Apply(ctx, input, "human")
			if tc.name == "duplicate" {
				if err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
					t.Fatal("duplicate setting must reject the edit")
				}
				return
			}
			if err != nil || after.DefaultTabStop == nil || *after.DefaultTabStop != desired || !bytes.Equal(document, s.pkg.document) {
				t.Fatalf("interval update or body preservation failed: %v", err)
			}
			reopened, err := Open(ctx, filename)
			if err != nil {
				t.Fatal(err)
			}
			if value := mustSnapshot(t, reopened).DefaultTabStop; value == nil || *value != desired {
				t.Fatalf("interval was not saved: %v", value)
			}
			if tc.settings != "" {
				raw := string(reopened.pkg.partData("word/options.xml", nil))
				mark, setting := strings.Index(raw, "<!-- keep -->"), strings.Index(raw, ":defaultTabStop ")
				switch tc.name {
				case "insert in order":
					if mark < 0 || setting <= mark || setting >= strings.Index(raw, "<w:autoHyphenation/>") {
						t.Fatalf("settings were not preserved in schema order: %s", raw)
					}
				case "replace":
					if setting < 0 || mark <= setting || !strings.Contains(raw, "<!-- keep --><w:compat/>") {
						t.Fatalf("other settings were not preserved: %s", raw)
					}
				}
			}
			historyRestore(t, reopened, "undo")
			if !bytes.Equal(original, fileBytes(t, filename)) {
				t.Fatal("undo did not restore the exact package")
			}
		})
	}
}
