package docx

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestTextBoxSizeUpdatesPairedExtentsAndUndoes(t *testing.T) {
	ctx := context.Background()
	textBox := inlineTextBox(7, "상자 내용")
	input := bodyXML(`<w:p><w:r><w:t>before</w:t></w:r>` + textBox + `</w:p><w:p><w:r><w:t>keep</w:t></w:r></w:p>`)
	s, filename := withDocument(t, input)
	original := fileBytes(t, filename)
	snapshot := mustSnapshot(t, s)
	run := snapshot.Blocks[0].Paragraph.Runs[1]
	if run.Object == nil || run.Object.TextBoxSize == nil || *run.Object.TextBoxSize != (TextBoxSizeEdit{2743200, 457200}) {
		t.Fatalf("text box sizing not projected: %+v", run.Object)
	}
	op := Operation{Type: "resize_textbox", TargetID: run.ID, TextBoxSize: &TextBoxSizeEdit{3175000, 762000}}
	batch := ApplyInput{SessionID: snapshot.ID, BaseRevision: snapshot.Revision, Operations: []Operation{op}}
	bad := batch
	bad.BaseRevision++
	if _, err := s.Apply(ctx, bad, "human"); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("stale text box resize was not atomically refused")
	}
	bad = batch
	bad.Operations = []Operation{{Type: op.Type, TargetID: run.ID, TextBoxSize: &TextBoxSizeEdit{0, 762000}}}
	if _, err := s.Apply(ctx, bad, "human"); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("out-of-range text box resize was not atomically refused")
	}
	if _, err := s.Apply(ctx, batch, "human"); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	saved := mustSnapshot(t, reopened).Blocks[0].Paragraph.Runs[1]
	extentXML := regexp.MustCompile(`<(?:wp:extent|a:ext)\b[^>]*(?:/>|></(?:wp:extent|a:ext)>)`)
	shapeLayout := func(xml string) string {
		return strings.ReplaceAll(strings.ReplaceAll(extentXML.ReplaceAllString(xml, ""), `<a:spAutoFit/>`, ""),
			`<dwtf:noAutofit xmlns:dwtf="`+drawingNS+`"/>`, "")
	}
	want := shapeLayout(input)
	if saved.Object == nil || saved.Object.TextBoxSize == nil || *saved.Object.TextBoxSize != *op.TextBoxSize ||
		!strings.Contains(string(reopened.pkg.document), ":noAutofit") || shapeLayout(string(reopened.pkg.document)) != want {
		t.Fatalf("modified XML outside the paired extents or lost data: %s", reopened.pkg.document)
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo changed source bytes")
	}
}

func TestTextBoxSizeKeepsUnsupportedVariantsProtected(t *testing.T) {
	regular := inlineTextBox(7, "원래 값")
	for name, item := range map[string]string{
		"legacy fallback":   mirroredBoxXML("원래 값", "원래 값"),
		"floating":          strings.ReplaceAll(regular, "wp:inline", "wp:anchor"),
		"mismatched extent": strings.Replace(regular, `<wp:extent cx="2743200"`, `<wp:extent cx="2500000"`, 1),
		"scaled text":       strings.Replace(regular, `<a:spAutoFit/>`, `<a:normAutofit fontScale="90000"/>`, 1),
		"rotated":           strings.Replace(regular, "<a:xfrm>", `<a:xfrm rot="5400000">`, 1),
		"locked shape":      strings.Replace(regular, `<wps:cNvSpPr txBox="1"/>`, `<wps:cNvSpPr txBox="1"><a:spLocks noResize="1"/></wps:cNvSpPr>`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			s, filename := withDocument(t, bodyXML("<w:p>"+item+"</w:p>"))
			before := fileBytes(t, filename)
			view := mustSnapshot(t, s)
			box := view.Blocks[0].Paragraph.Runs[0]
			if box.Object == nil || box.Object.TextBoxSize != nil {
				t.Fatalf("unsupported sizing projected: %+v", box.Object)
			}
			_, err := s.Apply(context.Background(), ApplyInput{SessionID: view.ID, BaseRevision: view.Revision,
				Operations: []Operation{{Type: "resize_textbox", TargetID: box.ID, TextBoxSize: &TextBoxSizeEdit{12700, 12700}}}}, "human")
			if err == nil || !bytes.Equal(before, fileBytes(t, filename)) {
				t.Fatal("unsupported text-box size update was not atomically refused")
			}
		})
	}
}

func TestCompatibilityTextBoxFixedSizeAfterWriterResave(t *testing.T) {
	if os.Getenv("FOLOOM_TEST_LIBREOFFICE") != "1" {
		t.Skip("set FOLOOM_TEST_LIBREOFFICE=1 to run Writer round trips")
	}
	writer, err := exec.LookPath("soffice")
	if err != nil {
		t.Fatal(err)
	}
	s, file := withDocument(t, bodyXML(`<w:p><w:r><w:t>before</w:t></w:r></w:p><w:p>`+
		inlineTextBox(9, "Proof box text")+`</w:p><w:p><w:r><w:t>after</w:t></w:r></w:p>`))
	view := mustSnapshot(t, s)
	box := view.Blocks[1].Paragraph.Runs[0]
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err = s.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
		{Type: "resize_textbox", TargetID: box.ID, TextBoxSize: &TextBoxSizeEdit{3175000, 762000}},
	}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	dir, profileDir := t.TempDir(), t.TempDir()
	profile := (&url.URL{Scheme: "file", Path: filepath.ToSlash(profileDir)}).String()
	cmd := exec.CommandContext(ctx, writer, "-env:UserInstallation="+profile, "--headless",
		"--convert-to", "docx:Office Open XML Text", "--outdir", dir, file)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Writer could not resave text box: %v %s", err, output)
	}
	native, err := Open(ctx, filepath.Join(dir, filepath.Base(file)))
	if err != nil {
		t.Fatal(err)
	}
	xml := string(native.pkg.document)
	frame := regexp.MustCompile(`<wp:extent\b[^>]*cx="3175000"[^>]*cy="762000"`)
	if !frame.MatchString(xml) || !strings.Contains(xml, "noAutofit") || !strings.Contains(xml, "Proof box text") ||
		!strings.Contains(xml, ">before<") || !strings.Contains(xml, ">after<") {
		t.Fatalf("Writer did not retain fixed frame, autofit mode, or text: %s", xml)
	}
	roundTrip := mustSnapshot(t, native)
	var resizedRun Run
	for _, run := range roundTrip.Blocks[1].Paragraph.Runs {
		if run.Object != nil && run.Object.Kind == "textbox" && run.Object.Text == "Proof box text" {
			resizedRun = run
			break
		}
	}
	if resizedRun.Object == nil || resizedRun.Object.TextBoxSize == nil ||
		*resizedRun.Object.TextBoxSize != (TextBoxSizeEdit{3175000, 762000}) {
		t.Fatal("resaved fixed box did not expose its size in Foloom")
	}
	nativePath := filepath.Join(dir, filepath.Base(file))
	originalNative := fileBytes(t, nativePath)
	next := TextBoxSizeEdit{3556000, 1066800}
	edited, err := native.Apply(ctx, ApplyInput{SessionID: roundTrip.ID, BaseRevision: roundTrip.Revision, Operations: []Operation{
		{Type: "resize_textbox", TargetID: resizedRun.ID, TextBoxSize: &next},
	}}, "human")
	if err != nil || edited.Revision != roundTrip.Revision+1 {
		t.Fatalf("could not resize Writer's fixed box: %v", err)
	}
	const newWidth = `cx="3556000" cy="1066800"`
	rawEdited := string(native.pkg.document)
	if strings.Count(rawEdited, newWidth) != 2 || !strings.Contains(rawEdited, "noAutofit") ||
		(strings.Contains(xml, "AlternateContent") && (!strings.Contains(rawEdited, "width:280.0000pt;height:84.0000pt") ||
			strings.Count(rawEdited, "Proof box text") != 2)) {
		t.Fatalf("second size did not retain both presentations: %s", rawEdited)
	}
	secondDir := t.TempDir()
	cmd = exec.CommandContext(ctx, writer, "-env:UserInstallation="+profile, "--headless",
		"--convert-to", "docx:Office Open XML Text", "--outdir", secondDir, nativePath)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Writer could not resave resized native box: %v %s", err, output)
	}
	secondNative, err := Open(ctx, filepath.Join(secondDir, filepath.Base(file)))
	if err != nil {
		t.Fatal(err)
	}
	secondView := mustSnapshot(t, secondNative)
	found := false
	for _, run := range secondView.Blocks[1].Paragraph.Runs {
		if run.Object != nil && run.Object.Kind == "textbox" && run.Object.Text == "Proof box text" &&
			run.Object.TextBoxSize != nil && *run.Object.TextBoxSize == next {
			found = true
		}
	}
	if !found {
		t.Fatal("second Writer save lost the fixed dimensions or repeat edit capability")
	}
	historyRestore(t, native, "undo")
	if !bytes.Equal(originalNative, fileBytes(t, nativePath)) {
		t.Fatal("undo did not restore the Writer source byte-for-byte")
	}
}
