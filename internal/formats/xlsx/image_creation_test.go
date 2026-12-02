package xlsx

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestAddNativeImagePreservesOtherDrawingAndHistory(t *testing.T) {
	original, err := excelize.OpenFile("../../../testdata/xlsx/compatibility/feature-rich.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	if _, err := original.NewSheet("Photo"); err != nil {
		t.Fatal(err)
	}
	if err := original.SetCellStr("Photo", "A1", "Caption"); err != nil {
		t.Fatal(err)
	}
	source, err := original.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "Workbook image.xlsx")
	if err := os.WriteFile(file, source.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	session, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	im := image.NewRGBA(image.Rect(0, 0, 66, 42))
	im.SetRGBA(1, 1, color.RGBA{100, 130, 180, 255})
	var payload bytes.Buffer
	if err := png.Encode(&payload, im); err != nil {
		t.Fatal(err)
	}
	initial := session.Snapshot()
	op := Operation{Type: "add_image", Sheet: "Photo", Cell: "B2", ImageBase64: base64.StdEncoding.EncodeToString(payload.Bytes())}
	saved, err := session.Apply(initial.Revision, "human", []Operation{op})
	if err != nil {
		t.Fatal(err)
	}
	objects, err := session.ReadSheetObjects("Photo")
	if err != nil || len(objects.Images) != 1 || objects.Images[0].Data != op.ImageBase64 ||
		objects.Images[0].Row != 1 || objects.Images[0].Column != 1 || objects.Images[0].Width != 66 || objects.Images[0].Height != 42 {
		t.Fatalf("unexpected saved image: %+v %v", objects, err)
	}
	written, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	_, part, _, err := conditionalPackageParts(written, "Photo")
	if err != nil {
		t.Fatal(err)
	}
	sheetRels := strings.Replace(part, "xl/worksheets/", "xl/worksheets/_rels/", 1) + ".rels"
	assertOtherPartsEqual(t, source.Bytes(), written, part, sheetRels, "[Content_Types].xml",
		"xl/drawings/foloomDrawing1.xml", "xl/drawings/_rels/foloomDrawing1.xml.rels", "xl/media/foloomimage1.png")
	if _, err := session.Apply(saved.Revision, "ai", []Operation{op}); err == nil {
		t.Fatal("accepted a second image at the same anchor")
	}
	op.Sheet = "Compatibility"
	appended, err := session.Apply(saved.Revision, "ai", []Operation{op})
	if err != nil {
		t.Fatal(err)
	}
	both, err := session.ReadSheetObjects("Compatibility")
	if err != nil || len(both.Images) != 2 || len(both.Charts) != 1 ||
		both.Images[1].Data != op.ImageBase64 || both.Images[1].Row != 1 || both.Images[1].Column != 1 ||
		both.Images[0].AltText != "Compatibility marker" || both.Charts[0].Title != "Amounts" {
		t.Fatalf("existing drawing was not preserved: %+v %v", both, err)
	}
	appendedBytes, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	assertOtherPartsEqual(t, written, appendedBytes, "[Content_Types].xml", "xl/drawings/drawing1.xml",
		"xl/drawings/_rels/drawing1.xml.rels", "xl/media/foloomimage2.png")
	restored, err := session.RestoreHistory(appended.Revision, "human", "undo")
	if restored.Revision != appended.Revision+1 || err != nil {
		t.Fatal(restored.Revision, err)
	}
	once, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(once, written) {
		t.Fatal("undo of appended image did not restore workbook bytes", err)
	}
	if _, err := session.RestoreHistory(restored.Revision, "human", "undo"); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(got, source.Bytes()) {
		t.Fatal("undo did not restore workbook bytes", err)
	}
}
