package pptx

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const testLayoutOne = "ppt/slideLayouts/slideLayout1.xml"

func TestMaterializeAndSwitchNativePlaceholders(t *testing.T) {
	sourceZIP, _, _, err := readPackage(twoLayouts(t))
	if err != nil {
		t.Fatal(err)
	}
	changes := make(map[string][]byte)
	placeholderDrawing := func(id string, attrs string) string {
		return `<p:sp><p:nvSpPr><p:cNvPr id="` + id + `" name="Layout sample"/><p:cNvSpPr/><p:nvPr><p:ph` +
			attrs + `/></p:nvPr></p:nvSpPr><p:spPr/><p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:r><a:t>Layout sample</a:t></a:r></a:p></p:txBody></p:sp>`
	}
	for _, name := range []string{testLayoutOne, alternateLayoutPart} {
		raw, err := readPart(entryByName(t, sourceZIP, name), 2<<20)
		if err != nil {
			t.Fatal(err)
		}
		children := placeholderDrawing("2", ` type="title"`) + placeholderDrawing("3", ` idx="1"`) +
			placeholderDrawing("4", ` type="ftr" idx="11" sz="quarter"`)
		const start = "<p:spTree>"
		begin, end := bytes.Index(raw, []byte(start)), bytes.Index(raw, []byte("</p:spTree>"))
		if begin < 0 || end <= begin {
			t.Fatalf("layout fixture lacks a writable shape tree: %s", name)
		}
		changes[name] = replaceStructureRange(raw, begin+len(start), end,
			`<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>`+children)
	}
	source, err := writeStructureParts(sourceZIP, structureParts{changes: changes})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	name := filepath.Join(t.TempDir(), "layout-placeholders.pptx")
	if err := os.WriteFile(name, source, 0600); err != nil {
		t.Fatal(err)
	}
	session, err := Open(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	added, err := session.Apply(ctx, 1, []Operation{{Structure: &SlideStructureEdit{Append: true, Layout: 1}}})
	if err != nil || added.Revision != 2 || len(added.Slides) != 2 {
		t.Fatalf("could not add a native placeholder slide: %d, %v", added.Revision, err)
	}
	slide := added.Slides[1]
	if !slices.Equal(slide.Runs, []string{"새 슬라이드", "내용"}) || !slices.Equal(slide.CompatibleLayouts, []int{2}) {
		t.Fatalf("unexpected placeholder slide: %+v", slide)
	}
	rawAfterAdd, err := session.Download(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	before, slides, _, err := readPackage(rawAfterAdd)
	if err != nil {
		t.Fatal(err)
	}
	newSlide := slides[1].name
	slideXML, err := readPart(entryByName(t, before, newSlide), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	placeholders, ok := readSlidePlaceholders(slideXML, "sld")
	if !ok || len(placeholders) != 2 || placeholders[0].key != (placeholderKey{kind: "title"}) ||
		placeholders[1].key != (placeholderKey{kind: "obj", index: 1}) || bytes.Contains(slideXML, []byte("Layout sample")) {
		t.Fatalf("expected native placeholder identities, without layout sample text: %s", slideXML)
	}
	for _, name := range []string{testLayoutOne, alternateLayoutPart} {
		got, err := readPart(entryByName(t, before, name), 2<<20)
		if err != nil || !bytes.Equal(got, changes[name]) {
			t.Fatalf("append rewrote original layout: %s", name)
		}
	}

	edited, err := session.Apply(ctx, 2, []Operation{{Slide: 2, Run: 2, ExpectedText: "내용", Text: "New content"}})
	if err != nil || edited.Slides[1].Runs[1] != "New content" {
		t.Fatalf("native placeholder run is not editable: %v", err)
	}
	rawAfterEdit, err := session.Download(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	before, _, _, err = readPackage(rawAfterEdit)
	if err != nil {
		t.Fatal(err)
	}
	switched, err := session.Apply(ctx, 3, []Operation{{Structure: &SlideStructureEdit{
		ChangeLayout: &SlideLayoutChange{Slide: 2, Expected: 1, Layout: 2},
	}}})
	if err != nil || switched.Slides[1].Layout != 2 || switched.Slides[1].Runs[1] != "New content" {
		t.Fatalf("compatible layout lost the native placeholder text: %v", err)
	}
	rawAfterSwitch, err := session.Download(ctx, 4)
	if err != nil {
		t.Fatal(err)
	}
	after, _, _, err := readPackage(rawAfterSwitch)
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range before.File {
		if member.Name != partRelationshipsName(newSlide) && !bytes.Equal(rawPart(t, member), rawPart(t, entryByName(t, after, member.Name))) {
			t.Errorf("compatible transition rewrote an unrelated member: %s", member.Name)
		}
	}
	if _, err := session.RestoreHistory(ctx, 4, "undo"); err != nil {
		t.Fatal(err)
	}
	restored, err := session.Download(ctx, 5)
	if err != nil || !bytes.Equal(rawAfterEdit, restored) {
		t.Fatalf("layout undo did not restore the original revision bytes: %v", err)
	}

	badLayout := bytes.Replace(changes[alternateLayoutPart], []byte(`idx="1"`), []byte(`idx="2"`), 1)
	blocked, err := writeStructureParts(before, structureParts{changes: map[string][]byte{alternateLayoutPart: badLayout}})
	if err != nil {
		t.Fatal(err)
	}
	_, blockedSlides, _, err := readPackage(blocked)
	if err != nil || blockedSlides[1].canChangeLayout {
		t.Fatalf("a layout with a mismatched index was offered: %v", err)
	}
	if _, err := slideLayoutCandidate(blocked, SlideLayoutChange{Slide: 2, Expected: 1, Layout: 2}); err == nil {
		t.Fatal("a mismatched index was accepted")
	}
}
