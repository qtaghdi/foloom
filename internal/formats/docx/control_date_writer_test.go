package docx

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCompatibilityNativeDateDisplayFormatsSurviveWriter(t *testing.T) {
	if os.Getenv("FOLOOM_TEST_LIBREOFFICE") != "1" {
		t.Skip("set FOLOOM_TEST_LIBREOFFICE=1 to run Writer round trips")
	}
	writer, err := exec.LookPath("soffice")
	if err != nil {
		t.Fatal(err)
	}
	inputDate := func(format, display string) string {
		return strings.NewReplacer(`w:val="yyyy-MM-dd"`, `w:val="`+format+`"`, `>2026-11-18</w:t>`, `>`+display+`</w:t>`).Replace(sampleDateControl)
	}
	_, filename := withDocument(t, bodyXML(`<w:p>`+inputDate("MM/dd/yyyy", "11/18/2026")+`</w:p><w:p>`+strings.Replace(inputDate("yyyy.MM.dd", "2026.11.18"), `w:val="42"`, `w:val="43"`, 1)+`</w:p>`))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir := t.TempDir()
	profile := (&url.URL{Scheme: "file", Path: filepath.ToSlash(t.TempDir())}).String()
	command := exec.CommandContext(ctx, writer, "-env:UserInstallation="+profile, "--headless", "--convert-to", "docx:Office Open XML Text", "--outdir", dir, filename)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("Writer could not resave the dates: %v %s", err, output)
	}
	reopened, err := Open(ctx, filepath.Join(dir, filepath.Base(filename)))
	if err != nil {
		t.Fatal(err)
	}
	for index, sample := range []struct{ format, before, after string }{
		{"MM/dd/yyyy", "11/18/2026", "02/29/2032"},
		{"yyyy.MM.dd", "2026.11.18", "2032.02.29"},
	} {
		view := mustSnapshot(t, reopened)
		run := view.Blocks[index].Paragraph.Runs[0]
		if run.Object == nil || run.Object.DateControl == nil || run.Object.DateControl.Format != sample.format || run.Object.Text != sample.before {
			t.Fatalf("Writer changed the inspected date display or editability: %+v\n%s", run, reopened.pkg.document)
		}
		next, err := reopened.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{{Type: "update_control_date", TargetID: run.ID, ExpectedText: "2026-11-18", Text: "2032-02-29"}}}, "human")
		if err != nil || next.Blocks[index].Paragraph.Runs[0].Object.Text != sample.after {
			t.Fatalf("Writer-saved date lost its display format on edit: %v", err)
		}
	}
}
