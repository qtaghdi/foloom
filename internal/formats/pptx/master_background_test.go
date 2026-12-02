package pptx

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChangeMasterBackgroundRetainsOverridesAndOtherParts(t *testing.T) {
	source, err := slideStructureCandidate(twoLayouts(t), SlideStructureEdit{Append: true, Layout: 2})
	if err != nil {
		t.Fatal(err)
	}
	archive, _, _, err := readPackage(source)
	if err != nil {
		t.Fatal(err)
	}
	const master = "ppt/slideMasters/slideMaster1.xml"
	masterXML, err := readPart(entryByName(t, archive, master), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	masterXML = bytes.Replace(masterXML, []byte("<p:cSld>"), []byte(`<p:cSld><p:bg><p:bgPr><a:solidFill><a:srgbClr val = 'E4F1EA'/></a:solidFill><a:effectLst/></p:bgPr></p:bg>`), 1)
	source, err = writeStructureParts(archive, structureParts{changes: map[string][]byte{master: masterXML}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	filename := filepath.Join(t.TempDir(), "master-background.pptx")
	if err := os.WriteFile(filename, source, 0600); err != nil {
		t.Fatal(err)
	}
	session, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	old, err := session.Snapshot()
	if err != nil || len(old.MasterBackgrounds) != 1 ||
		old.MasterBackgrounds[0] != (MasterBackground{Master: 1, Color: "#E4F1EA"}) {
		t.Fatalf("ineligible fixture: %+v, %v", old.MasterBackgrounds, err)
	}
	apply := func(revision int, edit SlideStructureEdit) (Snapshot, error) {
		return session.Apply(ctx, revision, []Operation{{Structure: &edit}})
	}
	for _, invalid := range []SlideStructureEdit{
		{MasterBackground: &MasterBackgroundChange{Master: 2, Expected: "#E4F1EA", Color: "#153A70"}},
		{MasterBackground: &MasterBackgroundChange{Master: 1, Expected: "#FFFFFF", Color: "#153A70"}},
		{MasterBackground: &MasterBackgroundChange{Master: 1, Expected: "#E4F1EA", Color: "#153"}},
		{Append: true, MasterBackground: &MasterBackgroundChange{Master: 1, Expected: "#E4F1EA", Color: "#153A70"}},
	} {
		if _, err := apply(1, invalid); err == nil {
			t.Fatalf("unsupported operation succeeded: %+v", invalid)
		}
	}
	still, err := session.Download(ctx, 1)
	if err != nil || !bytes.Equal(still, source) {
		t.Fatalf("rejected update modified the source: %v", err)
	}
	updated, err := apply(1, SlideStructureEdit{MasterBackground: &MasterBackgroundChange{Master: 1, Expected: "#E4F1EA", Color: "#153a70"}})
	if err != nil || updated.Revision != 2 || len(updated.MasterBackgrounds) != 1 ||
		updated.MasterBackgrounds[0].Color != "#153A70" || updated.Slides[0].Background != "#153A70" ||
		updated.Slides[1].Background != "#A34AB8" || !updated.CanUndo {
		t.Fatalf("unexpected changed state: %+v, %v", updated, err)
	}
	beforeArchive, _, _, err := readPackage(source)
	if err != nil {
		t.Fatal(err)
	}
	current, err := session.Download(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	afterArchive, _, _, err := readPackage(current)
	if err != nil {
		t.Fatal(err)
	}
	for _, oldPart := range beforeArchive.File {
		newPart := entryByName(t, afterArchive, oldPart.Name)
		if oldPart.Name == master {
			newXML, err := readPart(newPart, 2<<20)
			expected := bytes.Replace(masterXML, []byte("val = 'E4F1EA'"), []byte("val = '153A70'"), 1)
			if err != nil || !bytes.Equal(newXML, expected) {
				t.Fatalf("the edit changed other master XML: %v", err)
			}
			continue
		}
		if !bytes.Equal(rawPart(t, oldPart), rawPart(t, newPart)) {
			t.Errorf("unrelated ZIP entry changed: %s", oldPart.Name)
		}
	}
	undo, err := session.RestoreHistory(ctx, 2, "undo")
	if err != nil || undo.Revision != 3 || undo.Slides[0].Background != "#E4F1EA" || !undo.CanRedo {
		t.Fatalf("master color undo failed: %v", err)
	}
	restored, err := session.Download(ctx, 3)
	if err != nil || !bytes.Equal(restored, source) {
		t.Fatalf("undo did not restore the ZIP bytes: %v", err)
	}
}

func TestMasterBackgroundValueRejectsColorModifiersAndOtherFillKinds(t *testing.T) {
	const start = `<p:sldMaster xmlns:p="` + presentationNS + `" xmlns:a="` + drawingNS + `"><p:cSld><p:bg><p:bgPr>`
	const end = `</p:bgPr></p:bg></p:cSld></p:sldMaster>`
	const color = `<a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill>`
	for _, text := range []string{
		`<a:gradFill/>`,
		`<a:solidFill><a:schemeClr val="bg1"/></a:solidFill>`,
		`<a:solidFill><a:srgbClr val="FFFFFF"><a:alpha val="30000"/></a:srgbClr></a:solidFill>`,
		color + `<a:effectLst><a:glow rad="1000"/></a:effectLst>`,
		color + `<a:noFill/>`,
		strings.Replace(color, `val="FFFFFF"`, `val="FFFFFF" val="FF0000"`, 1),
	} {
		if value, span := masterBackgroundValue([]byte(start + text + end)); value != "" || span.start != 0 {
			t.Errorf("unsupported background may be mutated: %s", text)
		}
	}
}
