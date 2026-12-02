package pptx

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

const testMasterTitleStyle = `<p:txStyles><p:titleStyle><a:lvl1pPr><a:defRPr><a:latin typeface = '+mj-lt'/></a:defRPr></a:lvl1pPr></p:titleStyle></p:txStyles>`

func TestMasterTitleFontChangesOnlyExistingLatinTitleDefault(t *testing.T) {
	source := twoLayouts(t)
	archive, _, _, err := readPackage(source)
	if err != nil {
		t.Fatal(err)
	}
	const master = "ppt/slideMasters/slideMaster1.xml"
	masterXML, err := readPart(entryByName(t, archive, master), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	masterXML = bytes.Replace(masterXML, []byte("</p:sldMaster>"), []byte(testMasterTitleStyle+`</p:sldMaster>`), 1)
	source, err = writeStructureParts(archive, structureParts{changes: map[string][]byte{master: masterXML}})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	filename := filepath.Join(t.TempDir(), "master-title-font.pptx")
	if err := os.WriteFile(filename, source, 0600); err != nil {
		t.Fatal(err)
	}
	session, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	original, err := session.Snapshot()
	if err != nil || len(original.MasterTitleFonts) != 1 || original.MasterTitleFonts[0] != (MasterTitleFont{Master: 1, Family: "+mj-lt"}) {
		t.Fatalf("expected registered title default: %v, %v", original.MasterTitleFonts, err)
	}
	apply := func(revision int, change MasterTitleFontChange) (Snapshot, error) {
		return session.Apply(ctx, revision, []Operation{{Structure: &SlideStructureEdit{MasterTitleFont: &change}}})
	}
	for _, update := range []MasterTitleFontChange{
		{Master: 2, Expected: "+mj-lt", Family: "Courier New"},
		{Master: 1, Expected: "+mn-lt", Family: "Courier New"},
		{Master: 1, Expected: "+mj-lt", Family: "+mn-lt"},
		{Master: 1, Expected: "+mj-lt", Family: " Courier New"},
	} {
		if _, err := apply(1, update); err == nil {
			t.Fatalf("unsupported title edit succeeded: %+v", update)
		}
	}
	still, err := session.Download(ctx, 1)
	if err != nil || !bytes.Equal(still, source) {
		t.Fatalf("rejected update modified the file: %v", err)
	}

	updated, err := apply(1, MasterTitleFontChange{Master: 1, Expected: "+mj-lt", Family: "Courier New"})
	if err != nil || updated.Revision != 2 || !updated.CanUndo || len(updated.MasterTitleFonts) != 1 ||
		updated.MasterTitleFonts[0].Family != "Courier New" {
		t.Fatalf("expected saved title default and history: %v, %v", updated.MasterTitleFonts, err)
	}
	before, _, _, err := readPackage(source)
	if err != nil {
		t.Fatal(err)
	}
	current, err := session.Download(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	after, _, _, err := readPackage(current)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.File) != len(after.File) {
		t.Fatal("the title edit changed the package structure")
	}
	for _, oldPart := range before.File {
		newPart := entryByName(t, after, oldPart.Name)
		if oldPart.Name != master {
			if !bytes.Equal(rawPart(t, oldPart), rawPart(t, newPart)) {
				t.Errorf("unrelated ZIP entry changed: %s", oldPart.Name)
			}
			continue
		}
		newXML, err := readPart(newPart, 2<<20)
		expected := bytes.Replace(masterXML, []byte("typeface = '+mj-lt'"), []byte("typeface = 'Courier New'"), 1)
		if err != nil || !bytes.Equal(newXML, expected) {
			t.Fatalf("the edit changed other master XML: %v", err)
		}
	}
	undo, err := session.RestoreHistory(ctx, 2, "undo")
	if err != nil || undo.Revision != 3 || !undo.CanRedo {
		t.Fatalf("unexpected undo state: %+v, %v", undo, err)
	}
	restored, err := session.Download(ctx, 3)
	if err != nil || !bytes.Equal(restored, source) {
		t.Fatalf("undo did not restore package bytes: %v", err)
	}
}

func TestMasterTitleFontDoesNotGuessMissingOrAmbiguousDefaults(t *testing.T) {
	const root = `<p:sldMaster xmlns:p="` + presentationNS + `" xmlns:a="` + drawingNS + `">`
	for _, style := range [][]byte{
		bytes.ReplaceAll([]byte(testMasterTitleStyle), []byte("lvl1pPr"), []byte("lvl2pPr")),
		bytes.Replace([]byte(testMasterTitleStyle), []byte("</a:defRPr>"), []byte(`<a:latin typeface="Arial"/></a:defRPr>`), 1),
		bytes.Replace([]byte(testMasterTitleStyle), []byte("'+mj-lt'"), []byte(`'+mn-ea'`), 1),
		bytes.Replace([]byte(testMasterTitleStyle), []byte("'+mj-lt'"), []byte(`'+mj-lt' typeface="Arial"`), 1),
	} {
		if family, _ := readMasterTitleFont(append(append([]byte(root), style...), []byte("</p:sldMaster>")...)); family != "" {
			t.Errorf("unsupported title default was exposed: %s", style)
		}
	}
}
