package pptx

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func noteFixture(t *testing.T, owner string) []byte {
	t.Helper()
	const noteName = "ppt/notesSlides/notes.xml"
	initial := reorderFixture(t, firstSlideID, secondSlideID, "", "")
	initial = editStructureFixture(t, initial, noteName, func(string) string {
		shape := func(kind, text string) string {
			return `<p:sp><p:nvSpPr><p:nvPr><p:ph type="` + kind + `"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>` + text + `</a:t></a:r></a:p></p:txBody></p:sp>`
		}
		return `<p:notes xmlns:p="` + presentationNS + `" xmlns:a="` + drawingNS + `"><p:cSld><p:spTree>` +
			shape("sldNum", "2") + shape("body", "Before &amp; ready") + `</p:spTree></p:cSld></p:notes>`
	})
	archive, _, _, err := readPackage(initial)
	if err != nil {
		t.Fatal(err)
	}
	plan := structureParts{}
	plan.added = []structurePart{{name: partRelationshipsName(noteName), content: []byte(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + officeRelNS + `/slide" Target="../slides/` + owner + `"/></Relationships>`)}}
	result, err := writeStructureParts(archive, plan)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSpeakerNotesProtectSlideAndPackage(t *testing.T) {
	ctx := context.Background()
	for _, owner := range []string{"second.xml", "first.xml"} {
		t.Run(owner, func(t *testing.T) {
			initial := noteFixture(t, owner)
			file := filepath.Join(t.TempDir(), "Notes test.pptx")
			if err := os.WriteFile(file, initial, 0600); err != nil {
				t.Fatal(err)
			}
			session, err := Open(ctx, file)
			if err != nil {
				t.Fatal(err)
			}
			before, _ := session.Snapshot()
			notes := before.Slides[1].Notes
			editable := owner == "second.xml"
			if before.Slides[0].Notes != nil || notes == nil || len(notes.Runs) != 1 ||
				notes.Runs[0] != "Before & ready" || notes.Editable != editable {
				t.Fatalf("unexpected notes: %#v", notes)
			}
			operation := []Operation{{Slide: 2, Note: &SpeakerNotesEdit{Run: 1, ExpectedText: "Before & ready", Text: "Update <&> 발표"}}}
			after, err := session.Apply(ctx, 1, operation)
			if !editable {
				disk, readErr := os.ReadFile(file)
				if err == nil || readErr != nil || !bytes.Equal(initial, disk) {
					t.Fatal("unsupported note write changed package")
				}
				return
			}
			if err != nil || after.Revision != 2 || !after.CanUndo || after.Slides[1].Notes.Runs[0] != operation[0].Note.Text {
				t.Fatalf("note edit: %+v %v", after, err)
			}
			if _, err := session.Apply(ctx, 2, operation); !errors.Is(err, ErrConflict) {
				t.Fatalf("stale run text: %v", err)
			}
			disk, _ := os.ReadFile(file)
			original, _, _, _ := readPackage(initial)
			edited, _, _, _ := readPackage(disk)
			for _, part := range original.File {
				next := entryByName(t, edited, part.Name)
				if strings.HasSuffix(part.Name, "/notes.xml") {
					body, _ := readPart(next, 512<<10)
					old, _ := readPart(part, 512<<10)
					expected := strings.Replace(string(old), "Before &amp; ready", "Update &lt;&amp;&gt; 발표", 1)
					if string(body) != expected {
						t.Fatalf("note XML: %s", body)
					}
				} else if !bytes.Equal(rawPart(t, part), rawPart(t, next)) {
					t.Fatalf("unrelated part changed: %s", part.Name)
				}
			}
			if reverted, err := session.RestoreHistory(ctx, 2, "undo"); err != nil || reverted.Slides[1].Notes.Runs[0] != "Before & ready" {
				t.Fatalf("undo: %+v %v", reverted, err)
			}
		})
	}
}

func TestSpeakerNotesRejectEscapedWriteThatWouldBecomeReadOnly(t *testing.T) {
	ctx := context.Background()
	initial := editStructureFixture(t, noteFixture(t, "second.xml"), "ppt/notesSlides/notes.xml", func(data string) string {
		return strings.Replace(data, "<p:cSld>", "<p:cSld><!--"+strings.Repeat("x", maxWritableNotesXML-len(data)-16)+"-->", 1)
	})
	file := filepath.Join(t.TempDir(), "Notes limit.pptx")
	if err := os.WriteFile(file, initial, 0600); err != nil {
		t.Fatal(err)
	}
	session, err := Open(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	base, _ := session.Snapshot()
	if notes := base.Slides[1].Notes; notes == nil || !notes.Editable {
		t.Fatal("fixture must be editable before expanding escaped markup")
	}
	if _, err := session.Apply(ctx, base.Revision, []Operation{{Slide: 2, Note: &SpeakerNotesEdit{
		Run: 1, ExpectedText: "Before & ready", Text: strings.Repeat("&", 4096),
	}}}); err == nil {
		t.Fatal("oversized escaped note was accepted")
	}
	if disk, err := os.ReadFile(file); err != nil || !bytes.Equal(disk, initial) {
		t.Fatalf("rejected edit changed original: %v", err)
	}
}
