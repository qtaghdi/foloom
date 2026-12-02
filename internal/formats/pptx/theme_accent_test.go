package pptx

import (
	"bytes"
	"context"
	"encoding/xml"
	"os"
	"path/filepath"
	"testing"
)

func TestNativeThemeAccentEditsOnlyExactSlotAndUndoRestoresSource(t *testing.T) {
	ctx := context.Background()
	filename := filepath.Join(t.TempDir(), "theme-accent.pptx")
	if err := os.WriteFile(filename, starter, 0600); err != nil {
		t.Fatal(err)
	}
	session, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	baseline, err := session.Snapshot()
	if err != nil || len(baseline.ThemeAccents) != 6 ||
		baseline.ThemeAccents[1] != (ThemeAccent{Theme: 1, Slot: "accent2", Color: "#0369A3"}) {
		t.Fatalf("unexpected theme catalog: %+v / %v", baseline.ThemeAccents, err)
	}
	operation := func(choice ThemeAccentChange) []Operation {
		return []Operation{{Structure: &SlideStructureEdit{ThemeAccent: &choice}}}
	}
	for _, bad := range []ThemeAccentChange{
		{Theme: 2, Slot: "accent2", Expected: "#0369A3", Color: "#B33A60"},
		{Theme: 1, Slot: "accent7", Expected: "#0369A3", Color: "#B33A60"},
		{Theme: 1, Slot: "accent2", Expected: "#000000", Color: "#B33A60"},
	} {
		if _, err := session.Apply(ctx, 1, operation(bad)); err == nil {
			t.Fatalf("unexpected supported invalid update: %+v", bad)
		}
	}
	still, err := session.Download(ctx, 1)
	if err != nil || !bytes.Equal(still, starter) {
		t.Fatalf("rejected update modified the source: %v", err)
	}
	saved, err := session.Apply(ctx, 1, operation(ThemeAccentChange{Theme: 1, Slot: "accent2", Expected: "#0369A3", Color: "#b33a60"}))
	if err != nil || len(saved.ThemeAccents) != 6 || saved.ThemeAccents[1].Color != "#B33A60" || saved.Revision != 2 || !saved.CanUndo {
		t.Fatalf("unexpected saved theme state: %+v / %v", saved.ThemeAccents, err)
	}
	beforeArchive, _, _, err := readPackage(starter)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := session.Download(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	afterArchive, _, _, err := readPackage(updated)
	if err != nil {
		t.Fatal(err)
	}
	for _, before := range beforeArchive.File {
		after := entryByName(t, afterArchive, before.Name)
		if before.Name == "ppt/theme/theme1.xml" {
			old, err := readPart(before, 2<<20)
			if err != nil {
				t.Fatal(err)
			}
			original := readThemeAccents(old)["accent2"]
			want := replaceStructureRange(old, original.span.start, original.span.end, "B33A60")
			current, err := readPart(after, 2<<20)
			if err != nil || !bytes.Equal(current, want) {
				t.Fatalf("incorrect palette bytes: %v", err)
			}
		} else if !bytes.Equal(rawPart(t, before), rawPart(t, after)) {
			t.Errorf("unrelated ZIP entry changed: %s", before.Name)
		}
	}
	if _, err := session.RestoreHistory(ctx, 2, "undo"); err != nil {
		t.Fatal(err)
	}
	restored, err := session.Download(ctx, 3)
	if err != nil || !bytes.Equal(restored, starter) {
		t.Fatalf("undo did not restore exact starting bytes: %v", err)
	}
}

func TestThemeAccentRejectsThemeSharedByAnotherPackagePart(t *testing.T) {
	archive, _, _, err := readPackage(starter)
	if err != nil {
		t.Fatal(err)
	}
	name := "ppt/slideLayouts/_rels/slideLayout1.xml.rels"
	current, err := readPart(entryByName(t, archive, name), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := appendKnownChild(current, xml.Name{Space: packageRelNS, Local: "Relationships"},
		`<Relationship xmlns="`+packageRelNS+`" Id="themeExtra" Type="`+officeRelNS+`/theme" Target="../theme/theme1.xml"/>`)
	if err != nil {
		t.Fatal(err)
	}
	content, err := writeStructureParts(archive, structureParts{changes: map[string][]byte{name: updated}})
	if err != nil {
		t.Fatal(err)
	}
	_, _, metadata, err := readPackage(content)
	if err != nil || len(metadata.layouts) == 0 || len(metadata.layouts[0].themeAccents) != 0 {
		t.Fatalf("shared theme still editable: %+v / %v", metadata.layouts, err)
	}
	if _, err := applyThemeAccent(content, ThemeAccentChange{Theme: 1, Slot: "accent2", Expected: "#0369A3", Color: "#B33A60"}); err == nil {
		t.Fatal("a shared theme was changed")
	}
}
