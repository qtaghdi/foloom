package docx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func testReferenceGroup(instruction, cache string) string {
	return `<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> ` + instruction +
		` </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>` + cache +
		`</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r>`
}

func TestKnownBookmarkFieldsKeepAdjacentPlainTextEditable(t *testing.T) {
	const bookmark = `<w:p><w:bookmarkStart w:id="9" w:name="Source"/><w:r><w:t>Target title</w:t></w:r><w:bookmarkEnd w:id="9"/></w:p>`
	const left = `<w:r><w:t xml:space="preserve">Before </w:t></w:r>`
	const right = `<w:r><w:t xml:space="preserve"> after</w:t></w:r>`
	for _, item := range []struct {
		name, instruction, cache, display string
		missing, page, refresh            bool
	}{
		{"stale REF", `REF Source \h`, "cached", "Target title", false, false, true},
		{"pending PAGEREF", `PAGEREF Source \h`, "?", "?", false, true, false},
		{"missing REF", `REF Missing \h`, "cached", "cached", true, false, false},
		{"missing PAGEREF", `PAGEREF Missing \h`, "7", "7", true, true, false},
	} {
		t.Run(item.name, func(t *testing.T) {
			group := testReferenceGroup(item.instruction, item.cache)
			initial := bodyXML(bookmark + "<w:p>" + left + group + right + "</w:p>")
			s, path := withDocument(t, initial)
			previous := fileBytes(t, path)
			v := mustSnapshot(t, s)
			par := v.Blocks[1].Paragraph
			if par.StructureEditable || len(par.Runs) != 3 || !par.Runs[0].Editable || !par.Runs[2].Editable {
				t.Fatalf("surrounding runs or paragraph guard changed: %+v", par)
			}
			cache := par.Runs[1]
			if cache.Editable || cache.Text != item.display || cache.Link == nil || cache.Link.MissingTarget != item.missing ||
				cache.Link.PageReference != item.page || cache.Link.RefreshNeeded != item.refresh {
				t.Fatalf("reference cache or state changed: %+v", cache)
			}
			input := ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{
				{Type: "replace_run_text", TargetID: cache.ID, ExpectedText: item.display, Text: "prohibited"},
			}}
			if _, err := s.Apply(context.Background(), input, "ai"); err == nil || !bytes.Equal(previous, fileBytes(t, path)) {
				t.Fatal("field cache accepted ordinary text edits")
			}
			input.Operations[0].TargetID, input.Operations[0].ExpectedText, input.Operations[0].Text = par.Runs[2].ID, " after", " later"
			out, err := s.Apply(context.Background(), input, "human")
			if err != nil || out.Blocks[1].Paragraph.Runs[2].Text != " later" ||
				string(s.pkg.document) != strings.Replace(initial, " after</w:t>", " later</w:t>", 1) {
				t.Fatalf("separate text edit changed anything besides that run: %v", err)
			}
			historyRestore(t, s, "undo")
			if !bytes.Equal(previous, fileBytes(t, path)) {
				t.Fatal("undo did not restore the native file byte-for-byte")
			}
		})
	}
}

func TestBookmarkFieldProjectionDoesNotHideOtherOrProtectedGroups(t *testing.T) {
	const left = `<w:r><w:t xml:space="preserve">Before </w:t></w:r>`
	valid := testReferenceGroup(`REF Missing \h`, "cache")
	for _, test := range []struct{ name, content string }{
		{"locked", strings.Replace(valid, `w:fldCharType="begin"`, `w:fldCharType="begin" w:fldLock="1"`, 1)},
		{"unsupported switch", testReferenceGroup(`REF Missing \* CHARFORMAT`, "cache")},
		{"unrecognized field", testReferenceGroup(`SEQ Other \* ARABIC`, "1")},
		{"malformed", strings.Replace(valid, `w:fldCharType="separate"`, `w:fldCharType="end"`, 1)},
		{"two separate fields", valid + valid},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, _ := withDocument(t, bodyXML("<w:p>"+left+test.content+"</w:p>"))
			par := mustSnapshot(t, s).Blocks[0].Paragraph
			if len(par.Runs) < 6 || par.StructureEditable {
				t.Fatal("unsupported structure lost its markers or protection")
			}
			for _, run := range par.Runs {
				if run.Editable || run.Link != nil {
					t.Fatalf("unsupported structure was made editable or linked: %+v", run)
				}
			}
		})
	}
}

func TestKnownBookmarkFieldLeavesSpanningRangeTextProtected(t *testing.T) {
	doc := `<w:p><w:bookmarkStart w:id="9" w:name="Across"/><w:r><w:t>Start</w:t></w:r></w:p><w:p>` +
		`<w:r><w:t>This scope spans the reference</w:t></w:r>` + testReferenceGroup(`PAGEREF Missing \h`, "7") +
		`</w:p><w:p><w:bookmarkEnd w:id="9"/><w:r><w:t>End</w:t></w:r></w:p>`
	s, _ := withDocument(t, bodyXML(doc))
	p := mustSnapshot(t, s).Blocks[1].Paragraph
	if len(p.Runs) != 2 || p.Runs[0].Editable || p.Runs[1].Link == nil || !p.Runs[1].Link.MissingTarget {
		t.Fatal("range must continue protecting ordinary text around the recognized reference")
	}
}
