package pptx

import (
	"bytes"
	"context"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const alternateLayoutPart = "ppt/slideLayouts/slideLayout2.xml"

func TestAppendRegisteredLayoutPreservesMastersAndOriginalSlides(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "layout.pptx")
	original := twoLayouts(t)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	session, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	snapshot, err := session.Snapshot()
	if err != nil || len(snapshot.Layouts) != 2 || snapshot.Layouts[1] != (SlideLayout{ID: 2, Name: "Accent purple", Type: "blank", Master: 1}) {
		t.Fatalf("expected two existing layouts: %v (%v)", snapshot.Layouts, err)
	}
	for _, edit := range []SlideStructureEdit{{Append: true, Layout: 3}, {Append: true, Layout: -1}, {Delete: 1, Layout: 2}} {
		if _, err := session.Apply(ctx, 1, []Operation{{Structure: &edit}}); err == nil {
			t.Fatal("invalid explicit layout accepted")
		}
		raw, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(raw, original) {
			t.Fatalf("invalid layout rewrote the deck: %v", err)
		}
	}
	updated, err := session.Apply(ctx, 1, []Operation{{Structure: &SlideStructureEdit{Append: true, Layout: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Revision != 2 || len(updated.Slides) != 2 || len(updated.Layouts) != 2 {
		t.Fatalf("unexpected layout state: %+v", updated)
	}
	opened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	bytesSaved, err := opened.Download(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	old, oldSlides, _, err := readPackage(original)
	if err != nil {
		t.Fatal(err)
	}
	current, newSlides, _, err := readPackage(bytesSaved)
	if err != nil {
		t.Fatal(err)
	}
	rels, err := readRelationships(entryByName(t, current, partRelationshipsName(newSlides[1].name)))
	if err != nil || len(rels) != 1 || rels[0].Target != "/"+alternateLayoutPart {
		t.Fatalf("reopened slide does not target chosen layout: %+v (%v)", rels, err)
	}
	for _, member := range old.File {
		if member.Name == oldSlides[0].name || member.Name == partRelationshipsName(oldSlides[0].name) ||
			strings.HasPrefix(member.Name, "ppt/slideLayouts/") || strings.HasPrefix(member.Name, "ppt/slideMasters/") ||
			strings.HasPrefix(member.Name, "ppt/theme/") {
			if !bytes.Equal(rawPart(t, member), rawPart(t, entryByName(t, current, member.Name))) {
				t.Errorf("unrelated package part changed: %s", member.Name)
			}
		}
	}
}

func twoLayouts(t *testing.T) []byte {
	t.Helper()
	archive, _, _, err := readPackage(starter)
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		chunk, err := readPart(entryByName(t, archive, name), 4<<20)
		if err != nil {
			t.Fatal(err)
		}
		return chunk
	}
	appendXML := func(name, space, root, child string) []byte {
		next, err := appendKnownChild(read(name), xml.Name{Space: space, Local: root}, child)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	masterName := "ppt/slideMasters/slideMaster1.xml"
	master := read(masterName)
	position := bytes.Index(master, []byte(`</p:sldLayoutIdLst>`))
	if position == -1 {
		t.Fatal("starter master missing registered layout list")
	}
	master = replaceStructureRange(master, position, position, `<p:sldLayoutId id="2147483649" r:id="rIdAccent"/>`)
	masterRelName := partRelationshipsName(masterName)
	masterRel := appendXML(masterRelName, packageRelNS, "Relationships", `<Relationship xmlns="`+packageRelNS+`" Id="rIdAccent" Type="`+officeRelNS+`/slideLayout" Target="../slideLayouts/slideLayout2.xml"/>`)
	types := appendXML(contentTypeFile, contentTypeNS, "Types", `<Override xmlns="`+contentTypeNS+`" PartName="/`+alternateLayoutPart+`" ContentType="`+slideLayoutPartType+`"/>`)
	layout := `<p:sldLayout xmlns:p="` + presentationNS + `" xmlns:a="` + drawingNS + `" type="blank" preserve="1"><p:cSld name="Accent purple"><p:bg><p:bgPr><a:solidFill><a:srgbClr val="A34AB8"/></a:solidFill><a:effectLst/></p:bgPr></p:bg><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/></p:spTree></p:cSld></p:sldLayout>`
	result, err := writeStructureParts(archive, structureParts{
		changes: map[string][]byte{masterName: master, masterRelName: masterRel, contentTypeFile: types},
		added: []structurePart{{name: alternateLayoutPart, content: []byte(layout)}, {
			name: partRelationshipsName(alternateLayoutPart), content: read(partRelationshipsName("ppt/slideLayouts/slideLayout1.xml")),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}
