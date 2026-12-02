package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestTypedControlValuesPreservePresentationMetadata(t *testing.T) {
	const presentation = `<w15:appearance xmlns:w15="` + wordRepeatNS + `" w15:val="tags"/><w15:color xmlns:w15="` + wordRepeatNS + `" w:val="ff0000"/><w:tabIndex w:val="3"/>`
	const unchecked = `<w:sdt><w:sdtPr><w:id w:val="44"/><w14:checkbox xmlns:w14="` + word2010NS + `"><w14:checked w14:val="0"/><w14:checkedState w14:val="2612"/><w14:uncheckedState w14:val="2610"/></w14:checkbox></w:sdtPr><w:sdtContent><w:r><w:t>☐</w:t></w:r></w:sdtContent></w:sdt>`
	withPresentation := func(control string) string {
		return "<w:p>" + strings.Replace(control, "<w:sdtPr>", "<w:sdtPr>"+presentation, 1) + "</w:p>"
	}
	choice := strings.Replace(sampleChoiceControl, `w:val="42"`, `w:val="43"`, 1)
	ctx := context.Background()
	s, path := withDocument(t, bodyXML(withPresentation(sampleDateControl)+withPresentation(choice)+withPresentation(unchecked)))
	original := fileBytes(t, path)
	pkg := s.pkg
	off, on := false, true
	edits := []Operation{
		{Type: "update_control_date", ExpectedText: "2026-11-18", Text: "2032-02-29"},
		{Type: "update_control_choice", ExpectedText: "대기", Text: "완료 & 검토"},
		{Type: "update_control_checkbox", Checkbox: &CheckboxEdit{Expected: &off, Checked: &on}},
	}
	for i, op := range edits {
		view := mustSnapshot(t, s)
		run := view.Blocks[i].Paragraph.Runs[0]
		if run.Object == nil || !run.Object.Editable {
			t.Fatalf("presentation metadata hid %s: %+v", op.Type, run)
		}
		op.TargetID = run.ID
		if _, err := s.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{op}}, "human"); err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	view := mustSnapshot(t, reopened)
	date, dropdown, checkbox := view.Blocks[0].Paragraph.Runs[0].Object, view.Blocks[1].Paragraph.Runs[0].Object, view.Blocks[2].Paragraph.Runs[0].Object
	if date.DateControl == nil || date.DateControl.Value != "2032-02-29" ||
		dropdown.ChoiceControl == nil || dropdown.ChoiceControl.Value != "완료 & 검토" ||
		checkbox.Checkbox == nil || !*checkbox.Checkbox {
		t.Fatalf("updated native values did not reopen: %+v, %+v, %+v", date, dropdown, checkbox)
	}
	for _, nativeID := range []string{"42", "43", "44"} {
		if !bytes.Contains(reopened.pkg.document, []byte(`<w:id w:val="`+nativeID+`"/>`)) {
			t.Fatalf("edit changed native identity %s", nativeID)
		}
	}
	if bytes.Count(reopened.pkg.document, []byte(presentation)) != 3 {
		t.Fatal("edit changed the source presentation markup")
	}
	for _, part := range pkg.parts {
		if part.header.Name != "word/document.xml" && !bytes.Equal(part.data, reopened.pkg.partData(part.header.Name, nil)) {
			t.Fatalf("edit changed another package part: %s", part.header.Name)
		}
	}
	for range edits {
		historyRestore(t, reopened, "undo")
	}
	if !bytes.Equal(original, fileBytes(t, path)) {
		t.Fatal("undo did not restore the original file")
	}
}

func TestTypedControlRejectsOpaquePresentationMetadata(t *testing.T) {
	for name, props := range map[string]string{
		"invalid appearance":    `<e:appearance xmlns:e="` + wordRepeatNS + `" e:val="opaque"/>`,
		"wrong color namespace": `<e:color xmlns:e="` + wordRepeatNS + `" e:val="ff0000"/>`,
		"invalid color":         `<e:color xmlns:e="` + wordRepeatNS + `" w:val="F0X237"/>`,
		"unknown property":      `<e:opaque xmlns:e="` + wordRepeatNS + `" e:val="tags"/>`,
		"duplicate tab order":   `<w:tabIndex w:val="3"/><w:tabIndex w:val="8"/>`,
		"invalid tab order":     `<w:tabIndex w:val="-1"/>`,
		"unknown attribute":     `<w:tabIndex w:val="3" w:unsafe="opaque"/>`,
		"nested property":       `<w:tabIndex w:val="3"><w:lock w:val="contentLocked"/></w:tabIndex>`,
	} {
		t.Run(name, func(t *testing.T) {
			xml := strings.Replace(sampleChoiceControl, "<w:sdtPr>", "<w:sdtPr>"+props, 1)
			session, filename := withDocument(t, bodyXML("<w:p>"+xml+"</w:p>"))
			before := fileBytes(t, filename)
			view := mustSnapshot(t, session)
			run := view.Blocks[0].Paragraph.Runs[0]
			if run.Object == nil || run.Object.Editable {
				t.Fatalf("unsupported presentation exposed a writable control: %+v", run)
			}
			input := ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
				{Type: "update_control_choice", TargetID: run.ID, ExpectedText: "대기", Text: "완료 & 검토"},
			}}
			if _, err := session.Apply(context.Background(), input, "human"); err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
				t.Fatal("unsupported presentation allowed a write")
			}
		})
	}
}

func TestPlainContentControlUpdatesOnlyItsText(t *testing.T) {
	ctx := context.Background()
	control := `<w:sdt><w:sdtPr><w:id w:val="42"/><w:alias w:val="Company"/><w:text/></w:sdtPr><w:sdtContent><w:r><w:rPr><w:b/></w:rPr><w:t>before</w:t></w:r></w:sdtContent></w:sdt>`
	s, filename := withDocument(t, bodyXML(`<w:p><w:r><w:t>prefix</w:t></w:r>`+control+`</w:p>`))
	original := fileBytes(t, filename)
	v := mustSnapshot(t, s)
	run := v.Blocks[0].Paragraph.Runs[1]
	if run.Object == nil || !run.Object.Editable || run.Object.Label != "Company" {
		t.Fatal("plain control was not exposed")
	}
	op := Operation{Type: "update_control_text", TargetID: run.ID, ExpectedText: "stale", Text: " 새 값 & safe "}
	batch := ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{op}}
	if _, err := s.Apply(ctx, batch, "human"); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("stale control edit was applied")
	}
	batch.Operations[0].ExpectedText = "before"
	if _, err := s.Apply(ctx, batch, "human"); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	saved := mustSnapshot(t, reopened).Blocks[0].Paragraph.Runs[1]
	if saved.Object == nil || saved.Object.Text != op.Text ||
		!strings.Contains(string(reopened.pkg.document), `<w:id w:val="42"/><w:alias w:val="Company"/><w:text/>`) ||
		!strings.Contains(string(reopened.pkg.document), `<w:rPr><w:b/></w:rPr>`) {
		t.Fatal("the saved control lost its text or metadata")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo changed original package bytes")
	}
}

func TestContentControlRejectsLockedBoundAndPlaceholderText(t *testing.T) {
	for _, props := range []string{`<w:lock w:val="contentLocked"/>`, `<w:dataBinding w:xpath="/example"/>`, `<w:showingPlcHdr/>`} {
		ctx := context.Background()
		s, filename := withDocument(t, bodyXML(`<w:p><w:sdt><w:sdtPr>`+props+`<w:text/></w:sdtPr><w:sdtContent><w:r><w:t>original</w:t></w:r></w:sdtContent></w:sdt></w:p>`))
		original := fileBytes(t, filename)
		v := mustSnapshot(t, s)
		run := v.Blocks[0].Paragraph.Runs[0]
		if run.Object == nil || run.Object.Editable {
			t.Fatal("protected content control was editable")
		}
		if _, err := s.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
			{Type: "update_control_text", TargetID: run.ID, ExpectedText: "original", Text: "changed"},
		}}, "human"); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
			t.Fatal("protected content control was modified")
		}
	}
}

func TestPlainContentControlRetainsUnaffectedRunFormatting(t *testing.T) {
	ctx := context.Background()
	control := `<w:sdt><w:sdtPr><w:id w:val="42"/><w:text/></w:sdtPr><w:sdtContent>` +
		`<w:r><w:rPr/></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>팀🙂 이름</w:t></w:r>` +
		`<w:r><w:rPr><w:i/></w:rPr><w:t xml:space="preserve"> 변경 확인</w:t></w:r>` +
		`<w:r><w:t>!</w:t></w:r></w:sdtContent></w:sdt>`
	s, filename := withDocument(t, bodyXML(`<w:p>`+control+`</w:p>`))
	original := fileBytes(t, filename)
	v := mustSnapshot(t, s)
	run := v.Blocks[0].Paragraph.Runs[0]
	if run.Object == nil || !run.Object.Editable || run.Object.Text != "팀🙂 이름 변경 확인!" {
		t.Fatal("multi-run content control was not exposed")
	}
	op := Operation{Type: "update_control_text", TargetID: run.ID, ExpectedText: run.Object.Text, Text: "팀🙂 새 확인!"}
	if _, err := s.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{op}}, "human"); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	saved := mustSnapshot(t, reopened).Blocks[0].Paragraph.Runs[0]
	want := `<w:r><w:rPr/></w:r><w:r><w:rPr><w:b/></w:rPr><w:t xml:space="preserve">팀🙂 새</w:t></w:r>` +
		`<w:r><w:rPr><w:i/></w:rPr><w:t xml:space="preserve"> 확인</w:t></w:r><w:r><w:t>!</w:t></w:r>`
	if saved.Object == nil || saved.Object.Text != op.Text || !strings.Contains(string(reopened.pkg.document), want) {
		t.Fatal("the edit moved untouched text across formatting runs")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo changed original package bytes")
	}
}

func TestPlainContentControlInsertionRetainsDocumentAndCanBeEdited(t *testing.T) {
	ctx := context.Background()
	originalControl := `<w:sdt><w:sdtPr><w:id w:val="1"/><w:text/></w:sdtPr><w:sdtContent><w:r><w:t>Existing</w:t></w:r></w:sdtContent></w:sdt>`
	originalRun := `<w:r><w:rPr><w:b/></w:rPr><w:t>Prefix</w:t></w:r>`
	_, filename := withDocument(t, bodyXML(`<w:p>`+originalRun+`</w:p><w:p/>`+
		`<w:p>`+originalControl+`</w:p>`))
	rewritePackage(t, filename, func(_ string, data []byte) []byte { return data }, map[string][]byte{
		"word/header1.xml": []byte(`<h:hdr xmlns:h="` + wordNS + `"><h:p><h:sdt><h:sdtPr><h:id h:val="2"/><h:text/></h:sdtPr><h:sdtContent><h:r><h:t>Header</h:t></h:r></h:sdtContent></h:sdt></h:p></h:hdr>`),
	})
	original := fileBytes(t, filename)
	s, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	v := mustSnapshot(t, s)
	value := " 새 콘텐츠 & <값>🙂 "
	next, err := s.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
		{Type: "insert_control_text", TargetID: v.Blocks[0].ID, Text: value},
		{Type: "insert_control_text", TargetID: v.Blocks[1].ID, Text: "Second control"},
	}}, "ai")
	if err != nil {
		t.Fatal(err)
	}
	if next.Revision != v.Revision+1 || next.Sequence != v.Sequence+1 ||
		len(s.events) != 1 || s.events[0].TextOnly {
		t.Fatal("insertion did not commit as one structural change")
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	saved := mustSnapshot(t, reopened)
	run := saved.Blocks[0].Paragraph.Runs[1]
	if run.Object == nil || !run.Object.Editable || run.Object.Text != value ||
		!strings.Contains(string(reopened.pkg.document), originalControl) ||
		!strings.Contains(string(reopened.pkg.document), originalRun) ||
		!strings.Contains(string(reopened.pkg.document), `<dws:id dws:val="3"/>`) ||
		!strings.Contains(string(reopened.pkg.document), `<dws:id dws:val="4"/>`) {
		t.Fatal("insertion failed to preserve source content, unique IDs or initial text")
	}
	before, err := loadPackage(original)
	if err != nil {
		t.Fatal(err)
	}
	for i, item := range before.parts {
		if item.header.Name != "word/document.xml" && !bytes.Equal(item.data, reopened.pkg.parts[i].data) {
			t.Fatalf("insertion changed unrelated part %s", item.header.Name)
		}
	}
	updated, err := reopened.Apply(ctx, ApplyInput{SessionID: saved.ID, BaseRevision: saved.Revision, Operations: []Operation{
		{Type: "update_control_text", TargetID: run.ID, ExpectedText: value, Text: "Updated control"},
	}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Blocks[0].Paragraph.Runs[1].Object.Text != "Updated control" {
		t.Fatal("inserted control could not be edited")
	}
	historyRestore(t, reopened, "undo")
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo did not restore original package bytes")
	}
}

func TestPlainContentControlInsertionRejectsInvalidBatches(t *testing.T) {
	for _, tc := range []struct {
		name     string
		block    int
		text     string
		expected string
	}{
		{name: "tracked paragraph", block: 2, text: "invalid target"},
		{name: "blank", block: 1, text: " "},
		{name: "multiline", block: 1, text: "a\nb"},
		{name: "too long", block: 1, text: strings.Repeat("한", 342)},
		{name: "unexpected match text", block: 1, text: "valid", expected: "stale"},
		{name: "duplicate target", block: 0, text: "valid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, filename := withDocument(t, bodyXML(`<w:p/><w:p/>`+
				`<w:p><w:ins w:id="1"><w:r><w:t>Tracked</w:t></w:r></w:ins></w:p>`))
			original := fileBytes(t, filename)
			v := mustSnapshot(t, s)
			_, err := s.Apply(context.Background(), ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
				{Type: "insert_control_text", TargetID: v.Blocks[0].ID, Text: "Control"},
				{Type: "insert_control_text", TargetID: v.Blocks[tc.block].ID, Text: tc.text, ExpectedText: tc.expected},
			}}, "human")
			if err == nil || mustSnapshot(t, s).Revision != v.Revision || !bytes.Equal(original, fileBytes(t, filename)) {
				t.Fatal("invalid content control insertion modified the document")
			}
		})
	}
}

func TestImportedContentControlIdentityConflictsAreReadOnly(t *testing.T) {
	const plain = `<w:sdt><w:sdtPr><w:id w:val="42"/><w:text/></w:sdtPr><w:sdtContent><w:r><w:t>plain</w:t></w:r></w:sdtContent></w:sdt>`
	const checkbox = `<w:sdt><w:sdtPr><w:id w:val="42"/><f:checkbox xmlns:f="` + word2010NS + `"/></w:sdtPr><w:sdtContent><w:r><w:t>☐</w:t></w:r></w:sdtContent></w:sdt>`
	ctx := context.Background()
	off, on := false, true
	for _, tc := range []struct {
		name, body string
		op         Operation
	}{
		{"plain", "<w:p>" + plain + "</w:p>", Operation{Type: "update_control_text", ExpectedText: "plain", Text: "updated"}},
		{"unwrap", "<w:p>" + plain + "</w:p>", Operation{Type: "unwrap_control"}},
		{"date", "<w:p>" + sampleDateControl + "</w:p>", Operation{Type: "update_control_date", ExpectedText: "2026-11-18", Text: "2032-02-29"}},
		{"dropdown", "<w:p>" + sampleChoiceControl + "</w:p>", Operation{Type: "update_control_choice", ExpectedText: "대기", Text: "완료 & 검토"}},
		{"checkbox", "<w:p>" + checkbox + "</w:p>", Operation{Type: "update_control_checkbox", Checkbox: &CheckboxEdit{Expected: &off, Checked: &on}}},
		{"repeating item", repeatSample("<w15:repeatingSection/>", repeatFirst+repeatSecond), Operation{Type: "edit_repeat_section", ExpectedText: "first", RepeatSection: &RepeatSectionEdit{Action: "duplicate", Index: 1}}},
		{"repeating wrapper", repeatSample("<w15:repeatingSection/>", strings.Replace(repeatFirst, `w:val="42"`, `w:val="44"`, 1)+repeatSecond), Operation{Type: "edit_repeat_section", ExpectedText: "second", RepeatSection: &RepeatSectionEdit{Action: "delete", Index: 2}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			unique := strings.Replace(plain, `w:val="42"`, `w:val="-50"`, 1)
			omitted := strings.Replace(plain, `<w:id w:val="42"/>`, "", 1)
			malformed := strings.Replace(plain, `<w:id w:val="42"/>`, `<w:id w:val="53" w:unknown="keep"/>`, 1)
			_, filename := withDocument(t, bodyXML(tc.body+"<w:p>"+unique+omitted+malformed+"</w:p>"))
			headerID := " +00042 "
			if tc.name == "repeating wrapper" {
				headerID = "+00041"
			}
			header := []byte(`<w:hdr xmlns:w="` + wordNS + `"><w:p>` + strings.Replace(plain, `w:val="42"`, `w:val="`+headerID+`"`, 1) + `</w:p></w:hdr>`)
			rewritePackage(t, filename, func(_ string, data []byte) []byte { return data }, map[string][]byte{"word/header1.xml": header})
			session, err := Open(ctx, filename)
			if err != nil {
				t.Fatal(err)
			}
			original := fileBytes(t, filename)
			view := mustSnapshot(t, session)
			run := view.Blocks[0].Paragraph.Runs[0]
			if run.Object == nil || run.Object.Editable || run.Object.UnwrapEditable || run.Text == "" {
				t.Fatalf("conflicting control lost its preview or still advertises editing: %+v", run)
			}
			if repeat := run.Object.RepeatSection; repeat != nil && (repeat.Editable || repeat.StructuralEditable || len(repeat.Items) != 2) {
				t.Fatalf("conflicting repeating section lost its items or still advertises editing: %+v", repeat)
			}
			op := tc.op
			op.TargetID = run.ID
			_, err = session.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{op}}, "ai")
			if err == nil || !strings.Contains(err.Error(), "ambiguous DOCX content control identity") || !bytes.Equal(original, fileBytes(t, filename)) {
				t.Fatalf("conflicting control accepted a write or changed its package: %v", err)
			}
			siblings := view.Blocks[1].Paragraph.Runs
			if !siblings[0].Object.Editable || !siblings[1].Object.Editable || siblings[2].Object.Editable {
				t.Fatalf("unexpected permissions for unique, omitted or malformed identities: %#v", siblings)
			}
			for index := range 2 {
				view, err = session.Apply(ctx, batch(view, "update_control_text", view.Blocks[1].Paragraph.Runs[index], "updated"), "human")
				if err != nil {
					t.Fatal(err)
				}
			}
			root, err := parseXML(session.pkg.document)
			if err != nil {
				t.Fatal(err)
			}
			editedOmitted := root.child("body").children[1].children[1]
			if !bytes.Contains(session.pkg.document, []byte(tc.body)) ||
				editedOmitted.child("sdtPr").child("id") != nil || textContent(editedOmitted.child("sdtContent")) != "updated" ||
				!bytes.Contains(session.pkg.document, []byte(malformed)) || !bytes.Equal(session.pkg.partData("word/header1.xml", nil), header) {
				t.Fatal("editing a supported sibling changed a protected control or created a missing ID")
			}
			historyRestore(t, session, "undo")
			historyRestore(t, session, "undo")
			if !bytes.Equal(original, fileBytes(t, filename)) {
				t.Fatal("undo did not recover the original imported package")
			}
		})
	}
}
