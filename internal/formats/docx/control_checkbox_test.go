package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func checkboxChange(t *testing.T, s *Session, snapshot Snapshot, id, kind string, input CheckboxEdit) (Snapshot, error) {
	t.Helper()
	return s.Apply(context.Background(), ApplyInput{SessionID: snapshot.ID, BaseRevision: snapshot.Revision, Operations: []Operation{
		{Type: kind, TargetID: id, Checkbox: &input},
	}}, "human")
}

func TestCheckboxInsertAndNativeStateChange(t *testing.T) {
	s, path := withDocument(t, bodyXML(`<w:p><w:r><w:t>Review</w:t></w:r></w:p><w:p><w:r><w:t>Other</w:t></w:r><w:sdt><w:sdtPr><w:id w:val="1"/><w:text/></w:sdtPr><w:sdtContent><w:r><w:t>Existing</w:t></w:r></w:sdtContent></w:sdt></w:p>`))
	before := fileBytes(t, path)
	initial := mustSnapshot(t, s)
	if !initial.Blocks[0].Paragraph.CheckboxInsertable {
		t.Fatal("initial body paragraph does not permit a checkbox")
	}
	empty, checked := false, true
	inserted, err := checkboxChange(t, s, initial, initial.Blocks[0].ID, "insert_control_checkbox", CheckboxEdit{Checked: &empty, Label: "검토 & 승인"})
	if err != nil {
		t.Fatal(err)
	}
	run := inserted.Blocks[0].Paragraph.Runs[1]
	if run.Object == nil || run.Object.Checkbox == nil || *run.Object.Checkbox || !run.Object.Editable || run.Text != "☐" || run.Object.Label != "검토 & 승인" {
		t.Fatalf("unexpected unchecked content control: %+v", run.Object)
	}
	if !strings.Contains(string(s.pkg.document), `<fcb:id fcb:val="2"/>`) {
		t.Fatal("new native ID collides with existing content control")
	}
	originalPart := s.pkg
	raw := fileBytes(t, path)
	if _, err := checkboxChange(t, s, inserted, run.ID, "update_control_checkbox", CheckboxEdit{Checked: &empty, Expected: &checked}); err == nil ||
		!bytes.Equal(raw, fileBytes(t, path)) {
		t.Fatal("obsolete state changed the document")
	}
	updated, err := checkboxChange(t, s, inserted, run.ID, "update_control_checkbox", CheckboxEdit{Checked: &checked, Expected: &empty})
	if err != nil {
		t.Fatal(err)
	}
	run = updated.Blocks[0].Paragraph.Runs[1]
	if run.Object.Checkbox == nil || !*run.Object.Checkbox || run.Text != "☒" {
		t.Fatalf("unexpected checked content control: %+v", run)
	}
	expectedXML := strings.Replace(string(originalPart.document), `fcb14:val="0"`, `fcb14:val="1"`, 1)
	expectedXML = strings.Replace(expectedXML, "☐", "☒", 1)
	if string(s.pkg.document) != expectedXML {
		t.Fatal("checking changed XML outside the bit and display glyph")
	}
	for _, part := range originalPart.parts {
		if part.header.Name != "word/document.xml" && !bytes.Equal(part.data, s.pkg.partData(part.header.Name, nil)) {
			t.Fatalf("the check changed %s", part.header.Name)
		}
	}
	reopened, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(raw, fileBytes(t, path)) {
		t.Fatal("state undo changed bytes")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(before, fileBytes(t, path)) {
		t.Fatal("insertion undo changed bytes")
	}
}

func TestCheckboxRequiresCoherentStateAndHonorsNativeLocks(t *testing.T) {
	const checkbox = `<f:checkbox xmlns:f="` + word2010NS + `"><f:checkedState f:val="2612"/><f:uncheckedState f:val="2610"/></f:checkbox>`
	for _, tc := range []struct {
		name, props, glyph string
		edit               bool
	}{
		{"Writer runs with default state", checkbox, "☐", true},
		{"deletion lock", `<w:lock w:val="sdtLocked"/>` + checkbox, "☐", true},
		{"self closing default", `<f:checkbox xmlns:f="` + word2010NS + `"/>`, "☐", true},
		{"state mismatch", checkbox, "☒", false},
		{"custom glyph", strings.Replace(checkbox, "2612", "2713", 1), "☐", false},
		{"value lock", `<w:lock w:val="contentLocked"/>` + checkbox, "☐", false},
		{"binding", `<w:dataBinding/>` + checkbox, "☐", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `<w:p><w:sdt><w:sdtPr><w:id w:val="42"/>` + tc.props + `</w:sdtPr><w:sdtContent><w:r><w:rPr/></w:r><w:r><w:t>` + tc.glyph + `</w:t></w:r></w:sdtContent></w:sdt></w:p>`
			s, path := withDocument(t, bodyXML(body))
			v := mustSnapshot(t, s)
			run := v.Blocks[0].Paragraph.Runs[0]
			before := fileBytes(t, path)
			on, off := true, false
			updated, err := checkboxChange(t, s, v, run.ID, "update_control_checkbox", CheckboxEdit{Checked: &on, Expected: &off})
			if tc.edit {
				if err != nil || updated.Blocks[0].Paragraph.Runs[0].Object.Checkbox == nil || !*updated.Blocks[0].Paragraph.Runs[0].Object.Checkbox ||
					!strings.Contains(string(s.pkg.document), `w:val="42"`) {
					t.Fatalf("supported state failed: %v", err)
				}
			} else if err == nil || !bytes.Equal(before, fileBytes(t, path)) || run.Object.Editable {
				t.Fatal("protected checkbox accepted a state change")
			}
		})
	}
}
