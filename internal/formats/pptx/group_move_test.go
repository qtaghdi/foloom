package pptx

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const groupMoveOpening = `<deck:grpSp xmlns:deck="` + presentationNS + `" xmlns:draw="` + drawingNS + `"><deck:nvGrpSpPr><deck:cNvPr id="15" name="Group witness"/><deck:cNvGrpSpPr/><deck:nvPr/></deck:nvGrpSpPr><deck:grpSpPr><draw:xfrm><draw:off x="400000" y="600000"/><draw:ext cx="1500000" cy="1000000"/><draw:chOff x="50000" y="60000"/><draw:chExt cx="1000000" cy="1000000"/></draw:xfrm></deck:grpSpPr>`

func TestPPTXGroupMoveChangesOnlyParentOrigin(t *testing.T) {
	const name = "ppt/slides/slide1.xml"
	second := strings.Replace(importedPlainShape, `id="6"`, `id="18"`, 1)
	second = strings.Replace(second, `<draw:srgbClr val="f2c791"/>`, `<draw:schemeClr val="accent1"/>`, 1)
	group := groupMoveOpening + importedPlainShape + second + `</deck:grpSp>`
	source := editStructureFixture(t, starter, name, func(content string) string {
		return strings.Replace(content, "</p:spTree>", group+"</p:spTree>", 1)
	})
	f := filepath.Join(t.TempDir(), "Grouping witness.pptx")
	if err := os.WriteFile(f, source, 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	session, err := Open(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := session.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	root := initial.Slides[0].Objects[len(initial.Slides[0].Objects)-1]
	children := initial.Slides[0].GroupedObjects
	if root.ID != 15 || root.Kind != "group" || !root.MoveOnly || root.Authoring != nil || len(children) != 2 ||
		children[0].Preview == nil || children[1].Preview != nil ||
		children[0].GroupID != root.ID || children[1].GroupID != root.ID {
		t.Fatalf("movable group or its visual membership missing: %+v, %+v", root, children)
	}
	current := root.Geometry
	edge := int64(math.MaxInt32)
	if children[0].Geometry.X < current.X {
		edge = math.MinInt32
	}
	for _, next := range []Geometry{
		{X: current.X, Y: current.Y, CX: current.CX * 2, CY: current.CY * 2},
		{X: edge, Y: current.Y, CX: current.CX, CY: current.CY},
	} {
		if _, err := session.Apply(ctx, initial.Revision, []Operation{{Slide: 1, Object: &ObjectEdit{ID: root.ID, Expected: current, Geometry: next}}}); err == nil {
			t.Fatalf("group accepted unsupported geometry %+v", next)
		}
	}
	if rejected, err := os.ReadFile(f); err != nil || !bytes.Equal(rejected, source) {
		t.Fatal("a rejected geometry edit wrote to the source")
	}
	moved := current
	moved.X, moved.Y = current.X+360000, current.Y-180000
	result, err := session.Apply(ctx, initial.Revision, []Operation{{Slide: 1, Object: &ObjectEdit{ID: root.ID, Expected: current, Geometry: moved}}})
	if err != nil {
		t.Fatal(err)
	}
	for index, member := range result.Slides[0].GroupedObjects {
		previous := children[index]
		bounds := previous.Geometry
		bounds.X, bounds.Y = bounds.X+360000, bounds.Y-180000
		if member.GroupID != root.ID || member.Geometry != bounds {
			t.Fatalf("improper grouped geometry: %+v versus %+v", member.Geometry, bounds)
		}
	}
	disk, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	oldArchive, _, _, err := readPackage(source)
	if err != nil {
		t.Fatal(err)
	}
	newArchive, _, _, err := readPackage(disk)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range oldArchive.File {
		after := entryByName(t, newArchive, part.Name)
		if part.Name == name {
			oldBytes, _ := readPart(part, 4<<20)
			newBytes, _ := readPart(after, 4<<20)
			expected := bytes.Replace(oldBytes, []byte(`<draw:off x="400000" y="600000"/>`), []byte(`<draw:off x="760000" y="420000"/>`), 1)
			if !bytes.Equal(expected, newBytes) {
				t.Fatal("rotation, child geometry or other slide XML changed")
			}
		} else if !bytes.Equal(rawPart(t, part), rawPart(t, after)) {
			t.Fatalf("unrelated ZIP part changed: %s", part.Name)
		}
	}
	if _, err := session.RestoreHistory(ctx, result.Revision, "undo"); err != nil {
		t.Fatal(err)
	}
	undone, err := os.ReadFile(f)
	if err != nil || !bytes.Equal(undone, source) {
		t.Fatal("undo did not restore the exact original")
	}
}

func TestPPTXGroupMoveProtectsUnknownOrLockedGroups(t *testing.T) {
	for _, item := range []struct{ name, opening, contents string }{
		{"locked", strings.Replace(groupMoveOpening, "<deck:cNvGrpSpPr/>", `<deck:cNvGrpSpPr><draw:grpSpLocks noMove="1"/></deck:cNvGrpSpPr>`, 1), importedPlainShape},
		{"no-select", strings.Replace(groupMoveOpening, "<deck:cNvGrpSpPr/>", `<deck:cNvGrpSpPr><draw:grpSpLocks noSelect="true"/></deck:cNvGrpSpPr>`, 1), importedPlainShape},
		{"rotated", strings.Replace(groupMoveOpening, "<draw:xfrm>", `<draw:xfrm rot="60000">`, 1), importedPlainShape},
		{"flipped", strings.Replace(groupMoveOpening, "<draw:xfrm>", `<draw:xfrm flipH="1">`, 1), importedPlainShape},
		{"unknown group member", groupMoveOpening, importedPlainShape + "<deck:graphicFrame/>"},
		{"duplicate group id", strings.Replace(groupMoveOpening, `id="15"`, `id="6"`, 1), importedPlainShape},
		{"non-renderable member", groupMoveOpening, importedPlainShape + "<deck:sp/>"},
	} {
		t.Run(item.name, func(t *testing.T) {
			body := []byte(slideWithObjects(item.opening + item.contents + "</deck:grpSp>"))
			runs, err := scanSlide(body)
			if err != nil {
				t.Fatal(err)
			}
			previews, groups, err := scanGroupedPreviews(body, runs)
			if err != nil || len(groups) != 0 {
				t.Fatalf("unsupported group acquired geometry editing: %#v, %v", groups, err)
			}
			for _, preview := range previews {
				if preview.GroupID != 0 {
					t.Fatal("read-only member claims an editable parent")
				}
			}
		})
	}
}
