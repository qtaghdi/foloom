package docx

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func embeddedFixture(t *testing.T, oleKind, relationshipKind string, raw []byte) (*Session, string) {
	t.Helper()
	_, filename := createTest(t)
	icon, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aLioAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	rewritePackage(t, filename, func(name string, data []byte) []byte {
		if name == "word/document.xml" {
			object := `<w:r><w:object xmlns:v="` + vmlNS + `" xmlns:o="` + officeVMLNS + `" xmlns:r="` + officeRelNS + `"><v:shape id="_x0000_i1025"><v:imagedata r:id="olePicture"/></v:shape><o:OLEObject Type="` + oleKind + `" ProgID="Excel.Sheet.12" ShapeID="_x0000_i1025" r:id="olePayload"/></w:object></w:r>`
			return []byte(strings.Replace(string(data), `</w:p>`, object+`</w:p>`, 1))
		}
		return data
	}, map[string][]byte{
		documentRelationships:         []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="olePicture" Type="` + officeRelNS + `/image" Target="media/icon.png"/><Relationship Id="olePayload" Type="` + officeRelNS + `/` + relationshipKind + `" Target="embeddings/Source.xlsx"/></Relationships>`),
		"word/media/icon.png":         icon,
		"word/embeddings/Source.xlsx": raw,
	})
	session, err := Open(context.Background(), filename)
	if err != nil {
		t.Fatal(err)
	}
	return session, filename
}

func TestDOCXEmbeddedDownloadAndRasterPreserveOpaqueParts(t *testing.T) {
	ctx := context.Background()
	_, workbook := makeChartSeriesFixture(t, "bar")
	session, filename := embeddedFixture(t, "Embed", "package", workbook)
	view := mustSnapshot(t, session)
	run := view.Blocks[0].Paragraph.Runs[1]
	if run.Object == nil || run.Object.Editable || run.Object.Embedded == nil || run.Object.Embedded.Kind != "package" || !run.Object.Embedded.Raster {
		t.Fatalf("missing embedded metadata: %+v", run)
	}
	file, err := session.EmbeddedDocument(ctx, run.ID)
	if err != nil || file.Name != "Source.xlsx" || file.MIME != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" || !bytes.Equal(file.Data, workbook) {
		t.Fatalf("invalid embedded download: %+v %v", file.Name, err)
	}
	if picture, mime, err := session.Picture(ctx, run.ID); err != nil || len(picture) == 0 || mime != "image/png" {
		t.Fatalf("stored raster: %s %v", mime, err)
	}
	original := fileBytes(t, filename)
	if _, err := session.Apply(ctx, batch(view, "embedded_preview", run, "replace it"), "ai"); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("viewing must not grant permission to edit the object run")
	}
	next, err := session.Apply(ctx, batch(view, "replace_run_text", view.Blocks[0].Paragraph.Runs[0], "hello again"), "human")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.EmbeddedDocument(ctx, run.ID); err == nil {
		t.Fatal("stale embedded object ID accepted")
	}
	file, err = session.EmbeddedDocument(ctx, next.Blocks[0].Paragraph.Runs[1].ID)
	before, errBefore := loadPackage(original)
	if err != nil || errBefore != nil || !bytes.Equal(file.Data, workbook) || !bytes.Equal(before.partData(documentRelationships, nil), session.pkg.partData(documentRelationships, nil)) ||
		!bytes.Equal(before.partData("word/media/icon.png", nil), session.pkg.partData("word/media/icon.png", nil)) {
		t.Fatalf("adjacent edit changed embedded data, relationship or icon: %v", err)
	}
}

func TestDOCXEmbeddedLimitsLinksAndUnsupportedBinaries(t *testing.T) {
	_, workbook := makeChartSeriesFixture(t, "bar")
	for _, test := range []struct {
		ole, rel, want string
		data           []byte
	}{
		{"Link", "package", "link", workbook},
		{"Embed", "oleObject", "ole", workbook},
		{"Embed", "package", "ole", []byte("unrecognized embedded payload")},
	} {
		session, _ := embeddedFixture(t, test.ole, test.rel, test.data)
		run := mustSnapshot(t, session).Blocks[0].Paragraph.Runs[1]
		if run.Object.Embedded.Kind != test.want || !run.Object.Embedded.Raster {
			t.Fatalf("unsupported or linked object: %+v", run.Object.Embedded)
		}
		if _, err := session.EmbeddedDocument(context.Background(), run.ID); err == nil {
			t.Fatal("unsupported or linked payload download accepted")
		}
	}
}

func TestDOCXEmbeddedIconReplacementPreservesRelationshipAndHistory(t *testing.T) {
	ctx := context.Background()
	_, original := makeChartSeriesFixture(t, "bar")
	create := func(value string) []byte {
		book := excelize.NewFile()
		defer book.Close()
		if err := book.SetCellStr("Sheet1", "A1", value); err != nil {
			t.Fatal(err)
		}
		file, err := book.WriteToBuffer()
		if err != nil {
			t.Fatal(err)
		}
		return file.Bytes()
	}
	newWorkbook := create("New validated attachment")
	for _, test := range []struct {
		name, aspect string
		shared       bool
	}{
		{"valid icon", "Icon", false}, {"content preview", "Content", false}, {"shared icon", "Icon", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, path := embeddedFixture(t, "Embed", "package", original)
			rewritePackage(t, path, func(name string, data []byte) []byte {
				switch name {
				case "word/document.xml":
					return []byte(strings.ReplaceAll(string(data), `<o:OLEObject Type="Embed"`, `<o:OLEObject DrawAspect="`+test.aspect+`" Type="Embed"`))
				case documentRelationships:
					if test.shared {
						return []byte(strings.Replace(string(data), "</Relationships>", `<Relationship Id="reuse" Type="`+officeRelNS+`/package" Target="embeddings/Source.xlsx"/></Relationships>`, 1))
					}
				}
				return data
			}, nil)
			session, err := Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			view := mustSnapshot(t, session)
			run := view.Blocks[0].Paragraph.Runs[1]
			canReplace := !test.shared && test.aspect == "Icon"
			if run.Object.Embedded.Replaceable != canReplace {
				t.Fatalf("unexpected edit capability: %+v", run.Object.Embedded)
			}
			before := fileBytes(t, path)
			input := ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{{Type: "update_embedded_package", TargetID: run.ID, EmbeddedBase64: base64.StdEncoding.EncodeToString(newWorkbook)}}}
			next, err := session.Apply(ctx, input, "human")
			if !canReplace {
				if err == nil || !bytes.Equal(before, fileBytes(t, path)) {
					t.Fatal("content or shared attachment changed")
				}
				return
			}
			if err != nil || next.Revision != view.Revision+1 || next.History.Undo == 0 {
				t.Fatalf("icon change: %+v %v", next, err)
			}
			result, err := session.EmbeddedDocument(ctx, next.Blocks[0].Paragraph.Runs[1].ID)
			if err != nil || !bytes.Equal(result.Data, newWorkbook) {
				t.Fatalf("failed to read new bytes: %v", err)
			}
			prior, err := loadPackage(before)
			if err != nil {
				t.Fatal(err)
			}
			for _, part := range prior.parts {
				name := part.header.Name
				if name != "word/embeddings/Source.xlsx" && !bytes.Equal(part.data, session.pkg.partData(name, nil)) {
					t.Fatalf("replacement changed %s", name)
				}
			}
			if _, err := session.RestoreHistory(ctx, HistoryInput{SessionID: next.ID, BaseRevision: next.Revision, Direction: "undo"}, "human"); err != nil || !bytes.Equal(before, fileBytes(t, path)) {
				t.Fatalf("undo did not restore the exact parent bytes: %v", err)
			}
		})
	}
}
