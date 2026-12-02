package docx

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"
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
