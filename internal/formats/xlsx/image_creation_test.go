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
		"xl/drawings/foloomPicture1.xml", "xl/drawings/_rels/foloomPicture1.xml.rels", "xl/media/foloomPicture1.png")
	if _, err := session.Apply(saved.Revision, "ai", []Operation{op}); err == nil {
		t.Fatal("overwrote a worksheet with an existing drawing")
	}
	op.Sheet = "Compatibility"
	if _, err := session.Apply(saved.Revision, "ai", []Operation{op}); err == nil {
		t.Fatal("overwrote the original worksheet drawing")
	}
	restored, err := session.RestoreHistory(saved.Revision, "human", "undo")
	if restored.Revision != saved.Revision+1 || err != nil {
		t.Fatal(restored.Revision, err)
	}
	got, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(got, source.Bytes()) {
		t.Fatal("undo did not restore workbook bytes", err)
	}
}
