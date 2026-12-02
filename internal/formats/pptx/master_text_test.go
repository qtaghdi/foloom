package pptx

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testMasterTextBox = `<p:sp><p:nvSpPr><p:cNvPr id="77" name="Recurring label"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>
<p:spPr><a:xfrm><a:off x="914400" y="1828800"/><a:ext cx="3657600" cy="914400"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/></p:spPr>
<p:txBody><a:bodyPr><a:spAutoFit/></a:bodyPr><a:lstStyle/><a:p><a:r><a:rPr sz="1800"/><a:t>Before &amp; copy</a:t></a:r></a:p></p:txBody></p:sp>`

func TestMasterTextChangesOnlyRegisteredTextBoxRun(t *testing.T) {
	archive, _, _, err := readPackage(twoLayouts(t))
	if err != nil {
		t.Fatal(err)
	}
	const master = "ppt/slideMasters/slideMaster1.xml"
	raw, err := readPart(entryByName(t, archive, master), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	xml := bytes.Replace(raw, []byte("</p:spTree>"), []byte(testMasterTextBox+"</p:spTree>"), 1)
	source, err := writeStructureParts(archive, structureParts{changes: map[string][]byte{master: xml}})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	name := filepath.Join(t.TempDir(), "master-text.pptx")
	if err := os.WriteFile(name, source, 0600); err != nil {
		t.Fatal(err)
	}
	session, err := Open(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	original, err := session.Snapshot()
	if err != nil || len(original.MasterTexts) != 1 || original.MasterTexts[0] !=
		(MasterText{Master: 1, ID: 77, Name: "Recurring label", Text: "Before & copy"}) {
		t.Fatalf("unexpected initial master text: %v (%v)", original.MasterTexts, err)
	}
	apply := func(update MasterTextChange) (Snapshot, error) {
		return session.Apply(ctx, 1, []Operation{{Structure: &SlideStructureEdit{MasterText: &update}}})
	}
	for _, rejected := range []MasterTextChange{
		{Master: 1, ID: 78, ExpectedText: "Before & copy", Text: "After"},
		{Master: 1, ID: 77, ExpectedText: "Before", Text: "After"},
		{Master: 2, ID: 77, ExpectedText: "Before & copy", Text: "After"},
		{Master: 1, ID: 77, ExpectedText: "Before & copy", Text: strings.Repeat("한", 257)},
		{Master: 1, ID: 77, ExpectedText: "Before & copy", Text: "First\nSecond"},
	} {
		if _, err := apply(rejected); err == nil {
			t.Fatal("unsupported master text edit accepted")
		}
	}
	still, err := session.Download(ctx, 1)
	if err != nil || !bytes.Equal(still, source) {
		t.Fatalf("rejected master text edits changed the package: %v", err)
	}
	updated, err := apply(MasterTextChange{Master: 1, ID: 77, ExpectedText: "Before & copy", Text: "After < team"})
	if err != nil || updated.Revision != 2 || !updated.CanUndo || updated.MasterTexts[0].Text != "After < team" {
		t.Fatalf("master text edit failed: %v", err)
	}
	before, _, _, err := readPackage(source)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := session.Download(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	after, _, _, err := readPackage(saved)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range before.File {
		current := entryByName(t, after, entry.Name)
		if entry.Name == master {
			body, err := readPart(current, 2<<20)
			want := bytes.Replace(xml, []byte("Before &amp; copy"), []byte("After &lt; team"), 1)
			if err != nil || !bytes.Equal(body, want) {
				t.Fatalf("unexpected master XML change: %v", err)
			}
		} else if !bytes.Equal(rawPart(t, entry), rawPart(t, current)) {
			t.Errorf("unrelated ZIP entry changed: %s", entry.Name)
		}
	}
	if _, err := session.RestoreHistory(ctx, 2, "undo"); err != nil {
		t.Fatal(err)
	}
	restored, err := session.Download(ctx, 3)
	if err != nil || !bytes.Equal(restored, source) {
		t.Fatalf("undo did not restore the master package bytes: %v", err)
	}
}

func TestMasterTextIgnoresPlaceholdersAndAmbiguousShapes(t *testing.T) {
	for _, shape := range []string{
		strings.Replace(testMasterTextBox, "<p:nvPr/>", `<p:nvPr><p:ph type="title"/></p:nvPr>`, 1),
		strings.Replace(testMasterTextBox, "</a:r>", "</a:r><a:r><a:t>second</a:t></a:r>", 1),
		strings.Replace(testMasterTextBox, "</a:r>", "<a:t>duplicate</a:t></a:r>", 1),
		strings.Replace(testMasterTextBox, "><a:off", `><a:off malformed="1"`, 1) + testMasterTextBox,
		"<p:grpSp>" + testMasterTextBox + "</p:grpSp>",
	} {
		source := `<p:sldMaster xmlns:p="` + presentationNS + `" xmlns:a="` + drawingNS + `"><p:cSld><p:spTree>` +
			shape + "</p:spTree></p:cSld></p:sldMaster>"
		if records := readMasterTexts([]byte(source), 1); len(records) != 0 {
			t.Errorf("unsupported master text exposed: %s", shape)
		}
	}
}
