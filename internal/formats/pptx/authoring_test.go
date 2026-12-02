package pptx

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestNativeObjectAuthoringPreservesUnrelatedPackageMembers(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "authoring.pptx")
	session, err := Create(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	revision := 1
	apply := func(edit SlideObjectEdit) Snapshot {
		t.Helper()
		next, err := session.Apply(ctx, revision, []Operation{{Slide: 1, Authoring: &edit}})
		if err != nil {
			t.Fatal(err)
		}
		revision++
		if next.Revision != revision || !next.CanUndo {
			t.Fatalf("unexpected revision/history: %+v", next)
		}
		return next
	}
	add := func(kind, name, text string) Object {
		t.Helper()
		deck := apply(SlideObjectEdit{Add: &ObjectAddition{
			Kind: kind, Name: name, Text: text, Geometry: Geometry{X: 914400, Y: 914400, CX: 1828800, CY: 914400},
		}})
		object := deck.Slides[0].Objects[len(deck.Slides[0].Objects)-1]
		if object.Authoring == nil || object.Authoring.Kind != kind || object.Name != name || !object.Authoring.Delete {
			t.Fatalf("unexpected object: %+v", object)
		}
		return object
	}
	box := add("textBox", `Box & "text"`, "확인 <&>")
	ellipse := add("ellipse", "Ellipse", "표시")
	rect := add("rectangle", "Rectangle", "")
	style := TextStyle{Size: 24, Bold: true, Italic: true}
	apply(SlideObjectEdit{Format: &ObjectTextEdit{ID: box.ID, Style: style}})
	ordered := apply(SlideObjectEdit{Move: &ObjectOrderEdit{ID: box.ID, Direction: "forward"}})
	objects := ordered.Slides[0].Objects
	for _, check := range []struct {
		object Object
		text   string
		kind   string
	}{{objects[len(objects)-3], "표시", "ellipse"}, {objects[len(objects)-2], "확인 <&>", "textBox"}, {objects[len(objects)-1], "", "rectangle"}} {
		preview := check.object.Preview
		if preview == nil || preview.Kind != check.kind || preview.Run < 1 || ordered.Slides[0].Runs[preview.Run-1] != check.text {
			t.Fatalf("preview points to wrong run or shape: %+v for %s", preview, check.kind)
		}
	}
	if preview := objects[len(objects)-2].Preview; preview.Text != style {
		t.Fatalf("preview did not update text styling: %+v", preview)
	}
	if objects[len(objects)-3].ID != ellipse.ID || objects[len(objects)-2].ID != box.ID {
		t.Fatalf("drawing order unchanged: %+v", objects)
	}
	savedBytes, err := session.Download(ctx, revision)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	saved, err := reopened.Snapshot()
	if err != nil || saved.Slides[0].Objects[len(objects)-2].Authoring.Style == nil ||
		*saved.Slides[0].Objects[len(objects)-2].Authoring.Style != style {
		t.Fatalf("reopen style: %+v, %v", saved, err)
	}
	original, oldSlides, _, err := readPackage(starter)
	if err != nil {
		t.Fatal(err)
	}
	updated, _, _, err := readPackage(savedBytes)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range original.File {
		if part.Name != oldSlides[0].name && !bytes.Equal(rawPart(t, part), rawPart(t, entryByName(t, updated, part.Name))) {
			t.Errorf("unrelated part changed: %s", part.Name)
		}
	}
	for _, rejected := range []SlideObjectEdit{
		{Add: &ObjectAddition{Kind: "custom"}},
		{Delete: rect.ID, Format: &ObjectTextEdit{ID: rect.ID, Style: style}},
		{Delete: 4294967295},
		{Format: &ObjectTextEdit{ID: rect.ID, Style: TextStyle{Size: 500}}},
	} {
		if _, err := session.Apply(ctx, revision, []Operation{{Slide: 1, Authoring: &rejected}}); err == nil {
			t.Fatal("invalid authoring succeeded")
		}
		bytesAfterFailure, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(savedBytes, bytesAfterFailure) {
			t.Fatal("rejecting authoring rewrote the file", err)
		}
	}
	after := apply(SlideObjectEdit{Delete: rect.ID})
	if len(after.Slides[0].Objects) != len(objects)-1 {
		t.Fatal("deletion improperly changed the drawing tree")
	}
	if _, err := session.RestoreHistory(ctx, revision, "undo"); err != nil {
		t.Fatal(err)
	}
	restored, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(restored, savedBytes) {
		t.Fatal("undo did not restore original drawing XML", err)
	}
}

func TestAuthoringTreeRefusesInsertionOutsideSelfClosingTree(t *testing.T) {
	input := []byte(`<p:sld xmlns:p="` + presentationNS + `"><p:cSld><p:spTree/></p:cSld></p:sld>`)
	tree, err := inspectAuthoringTree(input)
	if err != nil || tree.insert != -1 {
		t.Fatalf("found insertion point outside closed tree: %d, %v", tree.insert, err)
	}
}
