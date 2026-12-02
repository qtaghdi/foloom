package docx

import (
	"bytes"
	"context"
	"testing"
)

const smartArtMoveFixture = `<w:p><w:r><w:rPr><w:i/></w:rPr><w:t>Above</w:t></w:r></w:p>
  <w:p/>
  <w:p><w:r><w:rPr><w:b/></w:rPr><w:t>Below</w:t></w:r></w:p>`
const writerSmartArtMoveProperties = `<w:pPr><w:pStyle w:val="Normal"/><w:widowControl/><w:bidi w:val="0"/><w:spacing w:before="0" w:after="160" w:line="278" w:lineRule="auto"/><w:jc w:val="start"/><w:rPr/></w:pPr>`

func smartArtMoveFixtureFile(t *testing.T, source string, edit func([]byte) []byte) (*Session, string) {
	t.Helper()
	ctx := context.Background()
	s, filename := withDocument(t, bodyXML(source))
	view := mustSnapshot(t, s)
	if _, err := s.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{{
		Type: "insert_smartart", TargetID: view.Blocks[1].ID,
		SmartArtInsert: &SmartArtInsert{Labels: []string{"Start", "Finish"}},
	}}}, "human"); err != nil {
		t.Fatal(err)
	}
	style := `<w:styles xmlns:w="` + wordNS + `"><w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:pPr><w:spacing w:after="160"/></w:pPr></w:style></w:styles>`
	rewritePackage(t, filename, func(part string, data []byte) []byte {
		switch part {
		case documentRelationships:
			return bytes.Replace(data, []byte(`</Relationships>`), []byte(`<Relationship Id="style" Type="`+officeRelNS+`/styles" Target="styles.xml"/></Relationships>`), 1)
		case "word/document.xml":
			return edit(data)
		default:
			return data
		}
	}, map[string][]byte{"word/styles.xml": []byte(style)})
	s, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	return s, filename
}

func TestMoveSmartArtPreservesWriterParagraphProperties(t *testing.T) {
	ctx := context.Background()
	s, filename := smartArtMoveFixtureFile(t, smartArtMoveFixture, func(data []byte) []byte {
		return bytes.Replace(data, []byte(`<dwc:r`), []byte(writerSmartArtMoveProperties+`<dwc:r`), 1)
	})
	before, pkg := fileBytes(t, filename), s.pkg
	view := mustSnapshot(t, s)
	run := view.Blocks[1].Paragraph.Runs[0]
	if run.Object == nil || !run.Object.MoveSmartArtUp || !run.Object.MoveSmartArtDown || !bytes.Contains(pkg.document, []byte(writerSmartArtMoveProperties)) {
		t.Fatalf("Writer-shaped paragraph did not expose whole placement movement: %+v", run.Object)
	}
	next, err := s.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
		{Type: "move_smartart_up", TargetID: run.ID},
	}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	moved := next.Blocks[0].Paragraph.Runs[0].Object
	if moved == nil || moved.MoveSmartArtUp || !moved.MoveSmartArtDown ||
		next.Blocks[1].Paragraph.Runs[0].Text != "Above" || !next.Blocks[1].Paragraph.Runs[0].Italic ||
		!next.Blocks[2].Paragraph.Runs[0].Bold || !bytes.Contains(s.pkg.document, []byte(writerSmartArtMoveProperties)) {
		t.Fatal("move altered visual paragraph properties, content, or order")
	}
	for _, part := range pkg.parts {
		if part.header.Name != "word/document.xml" && !bytes.Equal(part.data, s.pkg.partData(part.header.Name, nil)) {
			t.Fatalf("move modified %s", part.header.Name)
		}
	}
	historyRestore(t, s, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo did not restore complete original bytes")
	}
}

func TestMoveSmartArtRejectsUnsupportedCrossings(t *testing.T) {
	for _, tc := range []struct {
		name, prefix string
	}{
		{"mixed drawing paragraph", `<w:r><w:t>Neighbor text in same paragraph</w:t></w:r>`},
		{"unsafe visual paragraph", `<w:pPr><w:keepNext/></w:pPr>`},
		{"unknown style", `<w:pPr><w:pStyle w:val="Unknown"/></w:pPr>`},
		{"active mark", `<w:bookmarkStart w:id="1" w:name="Protected"/><w:bookmarkEnd w:id="1"/>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, filename := smartArtMoveFixtureFile(t, smartArtMoveFixture, func(data []byte) []byte {
				return bytes.Replace(data, []byte(`<dwc:r`), []byte(tc.prefix+`<dwc:r`), 1)
			})
			view := mustSnapshot(t, s)
			before := fileBytes(t, filename)
			var run Run
			for _, item := range view.Blocks[1].Paragraph.Runs {
				if item.Object != nil && item.Object.Kind == "smartart" {
					run = item
					break
				}
			}
			if run.Object == nil || run.Object.MoveSmartArtUp || run.Object.MoveSmartArtDown {
				t.Fatal("unsupported placement exposed movement")
			}
			_, err := s.Apply(context.Background(), ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
				{Type: "move_smartart_up", TargetID: run.ID},
			}}, "ai")
			if err == nil || !bytes.Equal(before, fileBytes(t, filename)) || mustSnapshot(t, s).Revision != view.Revision {
				t.Fatal("refused movement changed bytes or revision")
			}
		})
	}
}
