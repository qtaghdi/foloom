package docx

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func lockExample(control, mode string) string {
	return strings.Replace(control, "<w:sdtPr>", `<w:sdtPr><w:lock w:val="`+mode+`"/>`, 1)
}

func controlsWithRemovalLock() string {
	choice := strings.Replace(sampleChoiceControl, `<w:id w:val="42"/>`, `<w:id w:val="72"/>`, 1)
	return bodyXML("<w:p>" + lockExample(sampleDateControl, "sdtLocked") + "</w:p><w:p>" + lockExample(choice, "sdtLocked") + "</w:p>")
}

func controlLockEdits(t *testing.T, ctx context.Context, session *Session) Snapshot {
	t.Helper()
	type valueChange struct {
		kind, old, value string
	}
	for i, desired := range []valueChange{
		{"update_control_date", "2026-11-18", "2032-02-29"},
		{"update_control_choice", "대기", "완료 & 검토"},
	} {
		view := mustSnapshot(t, session)
		run := view.Blocks[i].Paragraph.Runs[0]
		if run.Object == nil || !run.Object.Editable || run.Object.UnwrapEditable || run.Object.ControlLock != "sdtLocked" {
			t.Fatalf("unexpected lock state for %s: %+v", desired.kind, run.Object)
		}
		reject := ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
			{Type: "unwrap_control", TargetID: run.ID},
		}}
		if _, err := session.Apply(ctx, reject, "human"); err == nil {
			t.Fatalf("an SDT-locked %s allowed removal", desired.kind)
		}
		edit := ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
			{Type: desired.kind, TargetID: run.ID, ExpectedText: desired.old, Text: desired.value},
		}}
		if _, err := session.Apply(ctx, edit, "human"); err != nil {
			t.Fatal(err)
		}
	}
	return mustSnapshot(t, session)
}

func assertLockedValues(t *testing.T, view Snapshot, session *Session, expectedIDs bool) {
	t.Helper()
	date := view.Blocks[0].Paragraph.Runs[0].Object
	choice := view.Blocks[1].Paragraph.Runs[0].Object
	if date == nil || date.ControlLock != "sdtLocked" || date.DateControl == nil || date.DateControl.Value != "2032-02-29" ||
		choice == nil || choice.ControlLock != "sdtLocked" || choice.ChoiceControl == nil || choice.ChoiceControl.Value != "완료 & 검토" {
		t.Fatalf("locks or values lost: date %+v, choice %+v", date, choice)
	}
	for _, text := range []string{"2032-02-29T00:00:00Z", `w:val="sdtLocked"`} {
		if !bytes.Contains(session.pkg.document, []byte(text)) {
			t.Fatalf("missing %q in native control: %s", text, session.pkg.document)
		}
	}
	if expectedIDs && (!bytes.Contains(session.pkg.document, []byte(`<w:id w:val="42"/>`)) ||
		!bytes.Contains(session.pkg.document, []byte(`<w:id w:val="72"/>`)) ||
		!bytes.Contains(session.pkg.document, []byte(`lastValue="done"`))) {
		t.Fatalf("native identities or cached selection changed: %s", session.pkg.document)
	}
}

func TestNativeControlRemovalLockAllowsValuesAndPreservesHistory(t *testing.T) {
	ctx := context.Background()
	session, filename := withDocument(t, controlsWithRemovalLock())
	original := fileBytes(t, filename)
	controlLockEdits(t, ctx, session)
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	assertLockedValues(t, mustSnapshot(t, reopened), reopened, true)
	historyRestore(t, reopened, "undo")
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo did not restore original controls and lock properties")
	}
}

func TestNativeControlValueLockModesStayProtected(t *testing.T) {
	for _, tc := range []struct{ declaration, mode string }{
		{`<w:lock w:val="contentLocked"/>`, "contentLocked"},
		{`<w:lock w:val="sdtContentLocked"/>`, "sdtContentLocked"},
		{`<w:lock w:val="invalid"/>`, ""},
		{`<w:lock w:val="sdtLocked" w:unknown="1"/>`, ""},
		{`<w:lock w:val="sdtLocked"/><w:lock w:val="unlocked"/>`, ""},
		{`<w:lock w:val="sdtLocked"/><w:dataBinding w:xpath="/date"/>`, "sdtLocked"},
		{`<w:lock w:val="sdtLocked"/><w15:repeatingSection xmlns:w15="http://schemas.microsoft.com/office/word/2012/wordml"/>`, "sdtLocked"},
	} {
		t.Run(tc.declaration, func(t *testing.T) {
			control := strings.Replace(sampleDateControl, "<w:sdtPr>", "<w:sdtPr>"+tc.declaration, 1)
			session, file := withDocument(t, bodyXML("<w:p>"+control+"</w:p>"))
			before := fileBytes(t, file)
			view := mustSnapshot(t, session)
			run := view.Blocks[0].Paragraph.Runs[0]
			if run.Object == nil || run.Object.Editable || run.Object.DateControl != nil || run.Object.ControlLock != tc.mode {
				t.Fatalf("unexpected protected control state: %+v", run.Object)
			}
			_, err := session.Apply(context.Background(), ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
				{Type: "update_control_date", TargetID: run.ID, ExpectedText: "2026-11-18", Text: "2032-02-29"},
			}}, "human")
			if err == nil || !bytes.Equal(before, fileBytes(t, file)) {
				t.Fatal("unsupported control was modified")
			}
		})
	}
}

func TestCompatibilityNativeControlRemovalLockSurvivesWriter(t *testing.T) {
	if os.Getenv("FOLOOM_TEST_LIBREOFFICE") != "1" {
		t.Skip("set FOLOOM_TEST_LIBREOFFICE=1 to run Writer round trips")
	}
	writer, err := exec.LookPath("soffice")
	if err != nil {
		t.Fatal(err)
	}
	session, filename := withDocument(t, controlsWithRemovalLock())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	controlLockEdits(t, ctx, session)
	dir := t.TempDir()
	profile := (&url.URL{Scheme: "file", Path: filepath.ToSlash(t.TempDir())}).String()
	command := exec.CommandContext(ctx, writer, "-env:UserInstallation="+profile, "--headless",
		"--convert-to", "docx:Office Open XML Text", "--outdir", dir, filename)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("Writer could not resave controls: %v %s", err, output)
	}
	reopened, err := Open(ctx, filepath.Join(dir, filepath.Base(filename)))
	if err != nil {
		t.Fatal(err)
	}
	view := mustSnapshot(t, reopened)
	assertLockedValues(t, view, reopened, false)
	choice := view.Blocks[1].Paragraph.Runs[0]
	updated, err := reopened.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
		{Type: "update_control_choice", TargetID: choice.ID, ExpectedText: "완료 & 검토", Text: "대기"},
	}}, "human")
	if err != nil || updated.Blocks[1].Paragraph.Runs[0].Object.ChoiceControl.Value != "대기" {
		t.Fatalf("Writer dropdown could not change its current choice through the original control: %v", err)
	}
}
