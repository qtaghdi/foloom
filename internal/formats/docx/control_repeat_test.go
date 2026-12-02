package docx

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"
)

const repeatFirst = `<w:sdt><w:sdtPr><w:id w:val="42"/><w15:repeatingSectionItem/></w:sdtPr><w:sdtContent><w:p><w:r><w:rPr><w:b/></w:rPr><w:t>first</w:t></w:r></w:p></w:sdtContent></w:sdt>`
const repeatSecond = `<w:sdt><w:sdtPr><w:id w:val="43"/><w15:repeatingSectionItem/></w:sdtPr><w:sdtContent><w:p><w:r><w:t>second</w:t></w:r></w:p></w:sdtContent></w:sdt>`

func repeatSample(properties, items string) string {
	return `<w:sdt xmlns:w15="` + wordRepeatNS + `"><w:sdtPr><w:id w:val="41"/><w:alias w:val="Checklist"/>` +
		properties + `</w:sdtPr><w:sdtContent>` + items + `</w:sdtContent></w:sdt>`
}

func repeatBatch(snapshot Snapshot, action, expected, text string, index int) ApplyInput {
	run := snapshot.Blocks[1].Paragraph.Runs[0]
	return ApplyInput{SessionID: snapshot.ID, BaseRevision: snapshot.Revision, Operations: []Operation{{
		Type: "edit_repeat_section", TargetID: run.ID, ExpectedText: expected, Text: text, RepeatSection: &RepeatSectionEdit{Action: action, Index: index},
	}}}
}

func TestRepeatingSectionEditDuplicateDeleteAndUndo(t *testing.T) {
	ctx := context.Background()
	document := bodyXML(`<w:p><w:pPr><w:sectPr/></w:pPr><w:r><w:t>before</w:t></w:r></w:p>` +
		repeatSample(`<w15:repeatingSection/>`, repeatFirst+repeatSecond) + `<w:p><w:r><w:t>after</w:t></w:r></w:p><w:sectPr/>`)
	s, filename := withDocument(t, document)
	initial := fileBytes(t, filename)
	before := mustSnapshot(t, s)
	repeat := before.Blocks[1].Paragraph.Runs[0].Object.RepeatSection
	if !repeat.Editable || !repeat.StructuralEditable || !reflect.DeepEqual(repeat.Items, []string{"first", "second"}) ||
		before.Blocks[1].Paragraph.SectionID != before.Blocks[2].Paragraph.SectionID ||
		before.Blocks[0].Paragraph.SectionID == before.Blocks[1].Paragraph.SectionID {
		t.Fatalf("unexpected repeat preview or section position: %+v", before)
	}
	if _, err := s.Apply(ctx, repeatBatch(before, "delete", "stale", "", 1), "human"); err == nil ||
		!bytes.Equal(initial, fileBytes(t, filename)) {
		t.Fatal("stale item changed the file")
	}
	afterText, err := s.Apply(ctx, repeatBatch(before, "update_text", "first", "검토 & 완료", 1), "human")
	if err != nil {
		t.Fatal(err)
	}
	textBytes := fileBytes(t, filename)
	afterClone, err := s.Apply(ctx, repeatBatch(afterText, "duplicate", "검토 & 완료", "", 1), "ai")
	if err != nil {
		t.Fatal(err)
	}
	items := afterClone.Blocks[1].Paragraph.Runs[0].Object.RepeatSection.Items
	if !reflect.DeepEqual(items, []string{"검토 & 완료", "검토 & 완료", "second"}) {
		t.Fatalf("unexpected duplicate sequence: %#v", items)
	}
	raw := string(s.pkg.document)
	if strings.Count(raw, `w:val="42"`) != 1 || strings.Count(raw, `<w15:repeatingSectionItem/>`) != 3 ||
		strings.Count(raw, `<w:rPr><w:b/></w:rPr>`) != 2 || !strings.Contains(raw, repeatSecond) {
		t.Fatal("duplication changed identities, styling or unrelated items")
	}
	afterDelete, err := s.Apply(ctx, repeatBatch(afterClone, "delete", "검토 & 완료", "", 2), "ai")
	if err != nil {
		t.Fatal(err)
	}
	if want := afterText.Blocks[1].Paragraph.Runs[0].Object.RepeatSection.Items; !reflect.DeepEqual(afterDelete.Blocks[1].Paragraph.Runs[0].Object.RepeatSection.Items, want) {
		t.Fatal("delete did not restore first and last items")
	}
	opened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	if len(mustSnapshot(t, opened).Blocks[1].Paragraph.Runs[0].Object.RepeatSection.Items) != 2 {
		t.Fatal("saved section did not reopen")
	}
	historyRestore(t, opened, "undo")
	historyRestore(t, opened, "undo")
	if !bytes.Equal(textBytes, fileBytes(t, filename)) {
		t.Fatal("duplicate undo did not restore exact text edits")
	}
	historyRestore(t, opened, "undo")
	if !bytes.Equal(initial, fileBytes(t, filename)) {
		t.Fatal("undo did not restore original file bytes")
	}
}

func TestRepeatingSectionProtection(t *testing.T) {
	for _, test := range []struct {
		name, marker, items string
		editable            bool
	}{
		{"no structural edits", `<w15:repeatingSection><w15:doNotAllowInsertDeleteSection/></w15:repeatingSection>`, repeatFirst, true},
		{"single item", `<w15:repeatingSection/>`, repeatFirst, true},
		{"bound", `<w:dataBinding w:xpath="/rows"/><w15:repeatingSection/>`, repeatFirst, false},
		{"duplicate IDs", `<w15:repeatingSection/>`, repeatFirst + repeatFirst, false},
		{"opaque item", `<w15:repeatingSection/>`, `<w:sdt><w:sdtPr><w:id w:val="42"/><w15:repeatingSectionItem/></w:sdtPr></w:sdt>`, false},
		{"locked", `<w:lock w:val="contentLocked"/><w15:repeatingSection/>`, repeatFirst, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, filename := withDocument(t, bodyXML(`<w:p/>`+repeatSample(test.marker, test.items)))
			raw := fileBytes(t, filename)
			v := mustSnapshot(t, s)
			if v.Blocks[1].Paragraph.Runs[0].Object.RepeatSection.Editable != test.editable {
				t.Fatal("unexpected repeat editability")
			}
			for _, action := range []string{"delete", "duplicate"} {
				if action == "duplicate" && test.name == "single item" {
					continue
				}
				if _, err := s.Apply(context.Background(), repeatBatch(v, action, "first", "", 1), "human"); err == nil ||
					!bytes.Equal(raw, fileBytes(t, filename)) || mustSnapshot(t, s).Revision != v.Revision {
					t.Fatal("protected repeat structure was changed")
				}
			}
		})
	}
}
