package docx

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"
)

func repeatInsertion(snapshot Snapshot, target string, payload *RepeatSectionInsert) ApplyInput {
	return ApplyInput{SessionID: snapshot.ID, BaseRevision: snapshot.Revision, Operations: []Operation{{
		Type: "insert_repeat_section", TargetID: target, RepeatInsert: payload,
	}}}
}

func TestInsertRepeatingSectionAddsWordCompatibilityAndNativeIdentities(t *testing.T) {
	ctx := context.Background()
	const before = `<w:p><w:r><w:t>Before</w:t></w:r></w:p>`
	const after = `<w:p><w:r><w:t>After</w:t></w:r></w:p>`
	existing := strings.Replace(repeatSample(`<w15:repeatingSection/>`, repeatFirst), `w:val="41"`, `w:val="1"`, 1)
	existing = strings.Replace(existing, `w:val="42"`, `w:val="2"`, 1)
	session, path := withDocument(t, bodyXML(before+existing+after+`<w:sectPr/>`))
	original := fileBytes(t, path)
	snapshot := mustSnapshot(t, session)
	if !snapshot.Blocks[0].Paragraph.RepeatInsertable || snapshot.Blocks[1].Paragraph.RepeatInsertable {
		t.Fatal("repeat insertion is advertised on the wrong anchors")
	}
	input := &RepeatSectionInsert{Title: "검토 목록 & 준비", Items: []string{"  첫 행  ", "두 번째 <항목>"}}
	now, err := session.Apply(ctx, repeatInsertion(snapshot, snapshot.Blocks[0].ID, input), "human")
	if err != nil {
		t.Fatal(err)
	}
	inserted := now.Blocks[1].Paragraph.Runs[0].Object
	if len(now.Blocks) != 4 || inserted.Label != input.Title || !inserted.RepeatSection.Editable ||
		!inserted.RepeatSection.StructuralEditable || !reflect.DeepEqual(inserted.RepeatSection.Items, input.Items) ||
		now.Blocks[3].Paragraph.Runs[0].Text != "After" {
		t.Fatalf("unexpected inserted content: %+v", inserted)
	}
	filename, _, settings, err := session.pkg.readSettings(nil)
	if err != nil || filename == "" || !repeatInsertCompatible(settings, err) {
		t.Fatalf("modern Word settings were not persisted: %s, %v", filename, err)
	}
	root, err := parseXML(session.pkg.document)
	if err != nil {
		t.Fatal(err)
	}
	section := root.child("body").children[1]
	sectionID, _ := readControlID(section.child("sdtPr").child("id"))
	ids, seen := []int64{sectionID}, map[string]bool{}
	for _, item := range section.child("sdtContent").children {
		id, _ := readControlID(item.child("sdtPr").child("id"))
		ids = append(ids, id)
		paraID := attribute(item.child("sdtContent").child("p"), word2010NS, "paraId")
		if len(paraID) != 8 || seen[paraID] {
			t.Fatal("new item requires its own Word paragraph ID")
		}
		seen[paraID] = true
	}
	if !reflect.DeepEqual(ids, []int64{3, 4, 5}) {
		t.Fatalf("unexpected allocated IDs: %v", ids)
	}
	if raw := string(session.pkg.document); !strings.Contains(raw, before) || !strings.Contains(raw, after) {
		t.Fatal("new section modified original paragraph bytes")
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	v := mustSnapshot(t, reopened)
	if _, err := reopened.Apply(ctx, repeatBatch(v, "duplicate", input.Items[0], "", 1), "ai"); err != nil {
		t.Fatal(err)
	}
	historyRestore(t, reopened, "undo")
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(fileBytes(t, path), original) {
		t.Fatal("insertion undo did not restore original package")
	}
}

func TestInsertRepeatingSectionRejectsLegacySettingsAndInvalidTargets(t *testing.T) {
	ctx := context.Background()
	payload := &RepeatSectionInsert{Title: "Checks", Items: []string{"Check 1"}}
	for _, mode := range []string{"legacy", "modern", "empty items", "bookmark", "table"} {
		t.Run(mode, func(t *testing.T) {
			body := `<w:p><w:r><w:t>Before</w:t></w:r></w:p>`
			if mode == "bookmark" {
				body = `<w:p><w:bookmarkStart w:id="2" w:name="protected"/><w:r><w:t>Before</w:t></w:r></w:p><w:p><w:bookmarkEnd w:id="2"/></w:p>`
			}
			if mode == "table" {
				body = `<w:tbl><w:tr><w:tc><w:p><w:r><w:t>Before</w:t></w:r></w:p></w:tc></w:tr></w:tbl>`
			}
			session, path := withDocument(t, bodyXML(body))
			if mode == "legacy" || mode == "modern" {
				settings := repeatCompatibilitySetting
				if mode == "legacy" {
					settings = strings.Replace(settings, `w:val="15"`, `w:val="14"`, 1)
				}
				rewritePackage(t, path, func(_ string, data []byte) []byte { return data }, map[string][]byte{
					"word/modern-settings.xml": []byte(settings),
					documentRelationships:      []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="settings" Type="` + officeRelNS + `/settings" Target="modern-settings.xml"/></Relationships>`),
				})
				var err error
				session, err = Open(ctx, path)
				if err != nil {
					t.Fatal(err)
				}
			}
			snapshot := mustSnapshot(t, session)
			id := snapshot.Blocks[0].ID
			if mode == "table" {
				id = snapshot.Blocks[0].Rows[0].Cells[0].Paragraphs[0].ID
			}
			input := payload
			if mode == "empty items" {
				input = &RepeatSectionInsert{Title: "Checks", Items: []string{" "}}
			}
			original := fileBytes(t, path)
			_, err := session.Apply(ctx, repeatInsertion(snapshot, id, input), "ai")
			if mode == "modern" {
				if err != nil || string(session.pkg.partData("word/modern-settings.xml", nil)) != repeatCompatibilitySetting {
					t.Fatalf("existing modern settings were not preserved: %v", err)
				}
				return
			}
			if err == nil || !bytes.Equal(original, fileBytes(t, path)) || mustSnapshot(t, session).Revision != snapshot.Revision {
				t.Fatal("denied repeat insertion changed document or revision")
			}
		})
	}
}
