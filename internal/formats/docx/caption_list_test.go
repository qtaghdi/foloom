package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func captionFixture(prefix, instruction, number, label string) string {
	return `<w:p><w:r><w:t xml:space="preserve">` + prefix + ` </w:t></w:r><w:fldSimple w:instr="` +
		escapeText(instruction) + `" w:dirty="true"><w:r><w:t>` + number +
		`</w:t></w:r></w:fldSimple><w:r><w:t xml:space="preserve">. ` + escapeText(label) + `</w:t></w:r></w:p>`
}

func TestCaptionListsAndHeadingsCoexistAndPersist(t *testing.T) {
	ctx := context.Background()
	session, filename := withDocument(t, bodyXML(`<w:p><w:r><w:t>Anchor</w:t></w:r></w:p>`+
		`<w:p><w:pPr><w:outlineLvl w:val="0"/></w:pPr><w:r><w:t>Overview</w:t></w:r></w:p>`+
		captionFixture("그림", figureSequence, "1", "개요 & 예시")+
		captionFixture("표", "SEQ Table", "1", "요약")+
		captionFixture("그림", figureSequence, "2", "두 번째")))
	before := fileBytes(t, filename)
	v := mustSnapshot(t, session)
	apply := func(action string, block int) (Snapshot, error) {
		return session.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
			{Type: "update_reference", TargetID: v.Blocks[block].ID, Reference: &ReferenceEdit{Action: action}},
		}}, "human")
	}
	for i, insertion := range []string{"insert_figure_list", "insert_table_list", "insert_toc"} {
		next, err := apply(insertion, i)
		if err != nil {
			t.Fatal(err)
		}
		v = next
	}
	saved := fileBytes(t, filename)
	for _, insertion := range []string{"insert_figure_list", "insert_table_list", "insert_toc"} {
		if _, err := apply(insertion, 3); err == nil || !bytes.Equal(saved, fileBytes(t, filename)) {
			t.Fatalf("%s did not reject a duplicate without changing the file", insertion)
		}
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	got := mustSnapshot(t, reopened)
	for i, expected := range []struct{ kind, text, code string }{
		{"figure_list", "그림 1. 개요 & 예시\n그림 2. 두 번째", figureListInstruction},
		{"table_list", "표 1. 요약", tableListInstruction},
		{"toc", "Overview", headingTOCInstruction},
	} {
		run := got.Blocks[i].Paragraph.Runs[0]
		if run.Editable || run.Object == nil || run.Object.Kind != expected.kind || run.Object.Text != expected.text ||
			!strings.Contains(string(reopened.pkg.document), escapeText(expected.code)) {
			t.Fatalf("unexpected %s cache: %+v", expected.kind, run)
		}
	}
	for range 3 {
		historyRestore(t, reopened, "undo")
	}
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo did not restore the original DOCX")
	}
}

func TestInsertCaptionListRejectsUnsupportedCaptionsAndDuplicates(t *testing.T) {
	table := captionFixture("Table", "SEQ Table", "1", "Caption")
	for name, extra := range map[string]string{
		"no captions":          "",
		"incorrect number":     captionFixture("Table", "SEQ Table", "other", "Unsupported"),
		"reset sequence":       captionFixture("Table", `SEQ Table \r 3`, "3", "Unsupported"),
		"nested result":        `<w:p><w:hyperlink>` + table + `</w:hyperlink></w:p>`,
		"complex caption":      `<w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText> SE</w:instrText></w:r><w:r><w:instrText>Q Table </w:instrText></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`,
		"existing native list": table + `<w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText> TOC \c</w:instrText></w:r><w:r><w:instrText>"TABLE"</w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`,
	} {
		t.Run(name, func(t *testing.T) {
			session, filename := withDocument(t, bodyXML(`<w:p/>`+extra))
			before := fileBytes(t, filename)
			v := mustSnapshot(t, session)
			if _, err := session.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
				{Type: "update_reference", TargetID: v.Blocks[0].ID, Reference: &ReferenceEdit{Action: "insert_table_list"}},
			}}, "human"); err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
				t.Fatal("invalid caption list changed the original DOCX")
			}
		})
	}
}

func TestFigureListIncludesCellCaptionsInBodyOrder(t *testing.T) {
	cell := captionFixture("그림", figureSequence, "2", "Cell caption")
	cell = strings.Replace(cell, "<w:fldSimple", `<w:bookmarkStart w:id="8" w:name="FoloomFigure8"/><w:fldSimple`, 1)
	cell = strings.Replace(cell, "</w:fldSimple>", `</w:fldSimple><w:bookmarkEnd w:id="8"/>`, 1)
	for _, merged := range []bool{false, true} {
		properties := ""
		if merged {
			properties = `<w:tcPr><w:gridSpan w:val="2"/></w:tcPr>`
		}
		table := `<w:tbl><w:tblGrid><w:gridCol w:w="3900"/></w:tblGrid><w:tr><w:tc>` + properties + cell + `</w:tc></w:tr></w:tbl>`
		session, filename := withDocument(t, bodyXML(`<w:p/>`+captionFixture("그림", figureSequence, "1", "Before")+
			table+captionFixture("그림", figureSequence, "3", "After")))
		before := fileBytes(t, filename)
		view := mustSnapshot(t, session)
		got, err := session.Apply(context.Background(), ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
			{Type: "update_reference", TargetID: view.Blocks[0].ID, Reference: &ReferenceEdit{Action: "insert_figure_list"}},
		}}, "human")
		if merged {
			if err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
				t.Fatal("merged cell caption produced a partial list")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		list := got.Blocks[0].Paragraph.Runs[0].Object
		if list == nil || list.Text != "그림 1. Before\n그림 2. Cell caption\n그림 3. After" {
			t.Fatal("caption order is incorrect", list)
		}
		historyRestore(t, session, "undo")
		if !bytes.Equal(before, fileBytes(t, filename)) {
			t.Fatal("undo did not restore the original list source")
		}
	}
}

func TestWriterCaptionListUpdatesOnlyUniformNativeCache(t *testing.T) {
	const (
		begin    = `<w:r><w:fldChar w:fldCharType="begin"/></w:r>`
		separate = `<w:r><w:fldChar w:fldCharType="separate"/></w:r>`
		end      = `<w:r><w:fldChar w:fldCharType="end"/></w:r>`
	)
	const old = `<w:r><w:rPr/><w:t>Old</w:t><w:br/></w:r><w:r><w:rPr/><w:t>label</w:t></w:r>`
	cache := `<w:p>` + begin + `<w:r><w:instrText xml:space="preserve"> TOC \c "Figure" \h </w:instrText></w:r>` + separate + old + end + `</w:p>`
	complexCaption := `<w:p><w:r><w:t xml:space="preserve">그림 </w:t></w:r>` + begin +
		`<w:r><w:instrText xml:space="preserve"> SEQ Figure \* ARABIC </w:instrText></w:r>` + separate +
		`<w:r><w:t>1</w:t></w:r>` + end + `<w:r><w:t>. New label</w:t></w:r></w:p>`
	for _, candidate := range []struct {
		name, cache string
		supported   bool
	}{
		{"uniform cache", cache, true},
		{"different cache styles", strings.Replace(cache, `<w:rPr/><w:t>label`, `<w:rPr><w:i/></w:rPr><w:t>label`, 1), false},
		{"locked native field", strings.Replace(cache, `w:fldCharType="begin"`, `w:fldCharType="begin" w:fldLock="1"`, 1), false},
	} {
		t.Run(candidate.name, func(t *testing.T) {
			session, filename := withDocument(t, bodyXML(complexCaption+candidate.cache))
			before := fileBytes(t, filename)
			beforeXML := bytes.Clone(session.pkg.document)
			view := mustSnapshot(t, session)
			run := view.Blocks[1].Paragraph.Runs[0]
			if !candidate.supported {
				if run.Object != nil && run.Object.Editable {
					t.Fatal("protected cache is editable")
				}
				_, err := session.Apply(context.Background(), ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
					{Type: "update_reference", TargetID: run.ID, Reference: &ReferenceEdit{Action: "update_caption_list"}},
				}}, "human")
				if err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
					t.Fatal("protected cache was changed")
				}
				return
			}
			if run.Object == nil || !run.Object.Editable || run.Object.Text != "Old\nlabel" {
				t.Fatal("cache did not project", run)
			}
			got, err := session.Apply(context.Background(), ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
				{Type: "update_reference", TargetID: run.ID, Reference: &ReferenceEdit{Action: "update_caption_list"}},
			}}, "human")
			if err != nil || got.Blocks[1].Paragraph.Runs[0].Object.Text != "그림 1. New label" {
				t.Fatal("failed to refresh cache", err)
			}
			newCache := `<w:r><w:rPr/>` + inlineXML("그림 1. New label") + `</w:r>`
			if !bytes.Equal(bytes.Replace(beforeXML, []byte(old), []byte(newCache), 1), session.pkg.document) {
				t.Fatal("refresh changed content outside the cache")
			}
			historyRestore(t, session, "undo")
			if !bytes.Equal(before, fileBytes(t, filename)) {
				t.Fatal("undo did not restore original bytes")
			}
		})
	}
}

func TestUpdateCaptionListPreservesSourceAndIndependentLists(t *testing.T) {
	ctx := context.Background()
	toc := func(code, text string) string {
		return `<w:p><w:fldSimple w:dirty="true" w:instr="` + escapeText(code) + `"><w:r><w:t xml:space="preserve">` + text + `</w:t></w:r></w:fldSimple></w:p>`
	}
	body := bodyXML(toc(figureListInstruction, "Old figure") + toc(tableListInstruction, "Old table") +
		captionFixture("Figure", figureSequence, "1", "New figure") +
		captionFixture("Table", "SEQ Table", "1", "New table"))
	session, filename := withDocument(t, body)
	before := fileBytes(t, filename)
	v := mustSnapshot(t, session)
	apply := func(v Snapshot, index int, revision uint64, edit ReferenceEdit) (Snapshot, error) {
		return session.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: revision, Operations: []Operation{
			{Type: "update_reference", TargetID: v.Blocks[index].Paragraph.Runs[0].ID, Reference: &edit},
		}}, "human")
	}
	if _, err := apply(v, 0, v.Revision+1, ReferenceEdit{Action: "update_caption_list"}); err == nil {
		t.Fatal("stale caption list update was accepted")
	}
	if _, err := apply(v, 0, v.Revision, ReferenceEdit{Action: "update_caption_list", Text: "external field"}); err == nil {
		t.Fatal("unexpected field data was accepted")
	}
	v, err := apply(v, 0, v.Revision, ReferenceEdit{Action: "update_caption_list"})
	if err != nil {
		t.Fatal(err)
	}
	if v.Blocks[0].Paragraph.Runs[0].Object.Text != "Figure 1. New figure" || v.Blocks[1].Paragraph.Runs[0].Object.Text != "Old table" {
		t.Fatal("updating the figure list changed the table list")
	}
	v, err = apply(v, 1, v.Revision, ReferenceEdit{Action: "update_caption_list"})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	expected := strings.NewReplacer(
		`<w:t xml:space="preserve">Old figure</w:t>`, inlineXML("Figure 1. New figure"),
		`<w:t xml:space="preserve">Old table</w:t>`, inlineXML("Table 1. New table"),
	).Replace(body)
	if string(reopened.pkg.document) != expected {
		t.Fatal("update changed the caption list field instructions or surrounding content")
	}
	historyRestore(t, reopened, "undo")
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo did not restore the original document")
	}
}

func TestUpdateCaptionListProtectsLockedField(t *testing.T) {
	session, filename := withDocument(t, bodyXML(captionFixture("Figure", figureSequence, "1", "Revised")+
		`<w:p><w:fldSimple w:dirty="true" w:fldLock="true" w:instr="`+escapeText(figureListInstruction)+`"><w:r><w:t>Locked</w:t></w:r></w:fldSimple></w:p>`))
	before := fileBytes(t, filename)
	v := mustSnapshot(t, session)
	run := v.Blocks[1].Paragraph.Runs[0]
	if run.Object == nil || run.Object.Editable {
		t.Fatal("locked list was exposed as editable")
	}
	if _, err := session.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
		{Type: "update_reference", TargetID: run.ID, Reference: &ReferenceEdit{Action: "update_caption_list"}},
	}}, "human"); err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("locked list update changed the file")
	}
}
