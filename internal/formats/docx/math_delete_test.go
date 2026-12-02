package docx

import (
	"bytes"
	"context"
	"testing"
)

func TestDeleteSupportedStructuredMathPreservesNeighborsAndUndo(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		add  MathEdit
	}{
		{"fraction", MathEdit{Action: "insert_fraction", Fraction: &MathFraction{Numerator: "x + 2", Denominator: "4"}}},
		{"root", MathEdit{Action: "insert_root", Expression: "18"}},
		{"matrix", MathEdit{Action: "insert_matrix", Matrix: [][]string{{"a", "b"}, {"c", "d"}}}},
		{"nested", MathEdit{Action: "insert_nested", Nested: &MathNested{Kind: "root_fraction", Numerator: "1", Denominator: "2"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const beforeText = `<w:r><w:rPr><w:b/></w:rPr><w:t>Before</w:t></w:r>`
			const afterText = `<w:r><w:rPr><w:i/></w:rPr><w:t>After</w:t></w:r>`
			session, filename := withDocument(t, bodyXML(`<w:p>`+beforeText+`</w:p><w:p>`+afterText+`</w:p>`))
			before := bytes.Clone(session.pkg.document)
			apply := func(view Snapshot, target string, value *MathEdit) (Snapshot, error) {
				return session.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{{
					Type: "update_math", TargetID: target, Math: value,
				}}}, "human")
			}
			view := mustSnapshot(t, session)
			withMath, err := apply(view, view.Blocks[0].ID, &tc.add)
			if err != nil {
				t.Fatal(err)
			}
			deletable := withMath.Blocks[0].Paragraph.Runs[1]
			if deletable.Object == nil || !deletable.Object.DeleteEditable {
				t.Fatal("safe native math deletion was not advertised")
			}
			originalMath := fileBytes(t, filename)
			removed, err := apply(withMath, deletable.ID, &MathEdit{Action: "delete"})
			if err != nil || len(removed.Blocks[0].Paragraph.Runs) != 1 || !bytes.Equal(session.pkg.document, before) {
				t.Fatalf("removal changed more than the selected OMML: %v", err)
			}
			reopened, err := Open(ctx, filename)
			if err != nil || len(mustSnapshot(t, reopened).Blocks[0].Paragraph.Runs) != 1 {
				t.Fatalf("saved deletion did not reopen: %v", err)
			}
			historyRestore(t, reopened, "undo")
			if !bytes.Equal(originalMath, fileBytes(t, filename)) {
				t.Fatal("undo did not restore the exact structured equation package")
			}
		})
	}
}

func TestStructuredEquationDeletionRejectsProtectedPayload(t *testing.T) {
	ctx := context.Background()
	root := func(properties, format string) string {
		return `<m:oMath xmlns:m="` + mathNS + `"><m:rad><m:radPr><m:degHide m:val="1"/></m:radPr><m:deg/><m:e><m:r>` +
			properties + format + `<m:t>LeaveThis</m:t></m:r></m:e></m:rad></m:oMath>`
	}
	for _, tc := range []struct {
		name  string
		body  string
		block int
	}{
		{"preserve styles even when text editable", `<w:p>` + root(`<w:rPr><w:b/></w:rPr>`, "") + `</w:p>`, 0},
		{"preserve metadata", `<w:p>` + root(`<m:rPr><m:sty m:val="p"/></m:rPr>`, "") + `</w:p>`, 0},
		{"preserve comments", `<w:p>` + root("", `<!-- original -->`) + `</w:p>`, 0},
		{"preserve bookmark range", `<w:p><w:bookmarkStart w:id="1" w:name="Keep"/><w:r><w:t>Before</w:t></w:r></w:p><w:p>` +
			root("", "") + `</w:p><w:p><w:bookmarkEnd w:id="1"/></w:p>`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session, filename := withDocument(t, bodyXML(tc.body))
			view := mustSnapshot(t, session)
			before := fileBytes(t, filename)
			run := view.Blocks[tc.block].Paragraph.Runs[0]
			if run.Object == nil || run.Object.DeleteEditable {
				t.Fatal("protected math advertised deletion")
			}
			_, err := session.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{{
				Type: "update_math", TargetID: run.ID, Math: &MathEdit{Action: "delete"},
			}}}, "ai")
			if err == nil || !bytes.Equal(before, fileBytes(t, filename)) || mustSnapshot(t, session).Revision != view.Revision {
				t.Fatal("denied math deletion changed bytes or revision")
			}
		})
	}
}
