package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestWriterDisplaySquareRootOnlyChangesItsText(t *testing.T) {
	const paragraph = `<w:p><w:pPr><w:jc w:val="left"/></w:pPr><w:r><w:rPr/><w:t/></w:r>`
	const math = `<m:oMath><m:rad><m:radPr><m:degHide m:val="1"/></m:radPr><m:deg/><m:e><m:r><m:t xml:space="preserve">129</m:t></m:r></m:e></m:rad></m:oMath>`
	const aligned = `<m:oMathParaPr><m:jc m:val="left"/></m:oMathParaPr>`
	wrap := func(properties, payload string) string {
		return paragraph + `<m:oMathPara xmlns:m="` + mathNS + `">` + properties + payload + `</m:oMathPara></w:p>`
	}
	for _, test := range []struct {
		name, body string
		editable   bool
	}{
		{"Writer aligned", wrap(aligned, math), true},
		{"default alignment", wrap("", math), true},
		{"mixed equation group", wrap(aligned, math+math), false},
		{"unknown wrapper markup", wrap(strings.Replace(aligned, "left", "unknown", 1), math), false},
		{"XML comment in wrapper", wrap(aligned, "<!-- owned by author -->"+math), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			const before = `<w:p><w:r><w:t>Before</w:t></w:r></w:p>`
			const after = `<w:p><w:r><w:t>After</w:t></w:r></w:p>`
			ctx := context.Background()
			session, path := withDocument(t, bodyXML(before+test.body+after))
			snapshot := mustSnapshot(t, session)
			original := fileBytes(t, path)
			run := snapshot.Blocks[1].Paragraph.Runs[1]
			if run.Object == nil || run.Object.Editable != test.editable || run.Object.DeleteEditable {
				t.Fatalf("unexpected display equation protection: %#v", run.Object)
			}
			apply := func(view Snapshot, id, action, text string) (Snapshot, error) {
				return session.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{{
					Type: "update_math", TargetID: id, Math: &MathEdit{Action: action, Expression: text},
				}}}, "human")
			}
			if _, err := apply(snapshot, run.ID, "delete", ""); err == nil || !bytes.Equal(original, fileBytes(t, path)) {
				t.Fatal("display equation deletion must not alter the document")
			}
			result, err := apply(snapshot, run.ID, "replace_root", "144")
			if !test.editable {
				if err == nil || !bytes.Equal(original, fileBytes(t, path)) || mustSnapshot(t, session).Revision != snapshot.Revision {
					t.Fatal("protected display editing must leave bytes and revision intact")
				}
				return
			}
			if err != nil || result.Blocks[1].Paragraph.Runs[1].Object.SquareRoot != "144" {
				t.Fatalf("display equation value was not updated: %v", err)
			}
			expected := bodyXML(before + strings.Replace(test.body, ">129<", ">144<", 1) + after)
			if !bytes.Equal(session.pkg.document, []byte(expected)) {
				t.Fatal("display equation wrapper or surrounding content changed")
			}
			reopened, err := Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			if reopenedRun := mustSnapshot(t, reopened).Blocks[1].Paragraph.Runs[1]; reopenedRun.Object.SquareRoot != "144" {
				t.Fatal("saved display equation did not reopen")
			}
			historyRestore(t, reopened, "undo")
			if !bytes.Equal(original, fileBytes(t, path)) {
				t.Fatal("undo did not restore the original package")
			}
		})
	}
}
