package docx

import (
	"bytes"
	"context"
	"testing"
)

func createPlacementDocument(t *testing.T) (*Session, string) {
	t.Helper()
	base, filename := withDocument(t, bodyXML(`<w:p><w:r><w:rPr><w:i/></w:rPr><w:t>Left</w:t></w:r></w:p><w:p/>`))
	view := mustSnapshot(t, base)
	_, err := base.Apply(context.Background(), ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
		{Type: "insert_smartart", TargetID: view.Blocks[0].ID, SmartArtInsert: &SmartArtInsert{Labels: []string{"First", "Finish"}}},
		{Type: "insert_smartart", TargetID: view.Blocks[1].ID, SmartArtInsert: &SmartArtInsert{Labels: []string{"Stay", "Visible"}}},
	}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	return base, filename
}

func TestDeleteSmartArtPlacementKeepsPartsAndOtherPlacement(t *testing.T) {
	ctx := context.Background()
	_, filename := createPlacementDocument(t)
	const right = `<w:r><w:rPr><w:b/></w:rPr><w:t>Right</w:t></w:r>`
	rewritePackage(t, filename, func(name string, data []byte) []byte {
		if name != "word/document.xml" {
			return data
		}
		return bytes.Replace(data, []byte(`</dwc:r></w:p>`), []byte(`</dwc:r>`+right+`</w:p>`), 1)
	}, nil)
	session, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	view := mustSnapshot(t, session)
	left, other := view.Blocks[0].Paragraph.Runs[1], view.Blocks[1].Paragraph.Runs[0]
	if !left.Object.DeleteEditable || !other.Object.DeleteEditable {
		t.Fatal("expected both native placements to be independently deletable")
	}
	before := fileBytes(t, filename)
	baseline := session.pkg
	now, err := session.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
		{Type: "delete_smartart", TargetID: left.ID},
	}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	runs := now.Blocks[0].Paragraph.Runs
	if len(runs) != 2 || runs[0].Text != "Left" || !runs[0].Italic || runs[1].Text != "Right" || !runs[1].Bold ||
		!now.Blocks[1].Paragraph.Runs[0].Object.DeleteEditable {
		t.Fatal("deleting one placement changed neighboring runs or the other diagram")
	}
	for _, part := range baseline.parts {
		if part.header.Name != "word/document.xml" && !bytes.Equal(part.data, session.pkg.partData(part.header.Name, nil)) {
			t.Fatalf("deletion rewrote or removed %s", part.header.Name)
		}
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	persisted := mustSnapshot(t, reopened)
	if len(persisted.Blocks[0].Paragraph.Runs) != 2 || persisted.Blocks[1].Paragraph.Runs[0].Object.SmartArt.Items[0] != "Stay" {
		t.Fatal("retained unused parts were treated as a live placement")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo did not restore original DOCX bytes")
	}
}

func TestDeleteSmartArtPlacementProtectsOpaqueOrSharedSource(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"opaque property", "anchored", "hidden duplicate", "bookmark range"} {
		t.Run(name, func(t *testing.T) {
			_, filename := createPlacementDocument(t)
			rewritePackage(t, filename, func(part string, data []byte) []byte {
				if part != "word/document.xml" {
					return data
				}
				switch name {
				case "opaque property":
					return bytes.Replace(data, []byte(`name="Diagram 1"`), []byte(`name="Diagram 1" custom="preserve"`), 1)
				case "anchored":
					return bytes.Replace(bytes.Replace(data, []byte(`<wp:inline `), []byte(`<wp:anchor `), 1), []byte(`</wp:inline>`), []byte(`</wp:anchor>`), 1)
				case "hidden duplicate":
					start := bytes.Index(data, []byte(`<dwc:r `))
					end := bytes.Index(data, []byte(`</dwc:r>`)) + len(`</dwc:r>`)
					duplicate := bytes.Replace(data[start:end], []byte(`id="1" name="Diagram 1"`), []byte(`id="100" name="Hidden Diagram"`), 1)
					opaque := append([]byte(`<w:sdt><w:sdtContent><w:p>`), duplicate...)
					opaque = append(opaque, []byte(`</w:p></w:sdtContent></w:sdt></w:body>`)...)
					return bytes.Replace(data, []byte(`</w:body>`), opaque, 1)
				default:
					data = bytes.Replace(data, []byte(`<w:body>`), []byte(`<w:body><w:p><w:bookmarkStart w:id="1" w:name="Range"/></w:p>`), 1)
					return bytes.Replace(data, []byte(`</w:body>`), []byte(`<w:p><w:bookmarkEnd w:id="1"/></w:p></w:body>`), 1)
				}
			}, nil)
			session, err := Open(ctx, filename)
			if err != nil {
				t.Fatal(err)
			}
			view := mustSnapshot(t, session)
			block := 0
			if name == "bookmark range" {
				block = 1
			}
			run := view.Blocks[block].Paragraph.Runs[1]
			before := fileBytes(t, filename)
			if run.Object == nil || run.Object.DeleteEditable {
				t.Fatal("protected placement advertised deletion")
			}
			_, err = session.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
				{Type: "delete_smartart", TargetID: run.ID},
			}}, "human")
			if err == nil || !bytes.Equal(fileBytes(t, filename), before) || mustSnapshot(t, session).Revision != view.Revision {
				t.Fatal("refused deletion changed the file or revision")
			}
		})
	}
}
