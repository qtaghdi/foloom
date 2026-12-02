package officeqa

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/pptx"
)

func TestImpressResavesSlideOrderAndMovedObjects(t *testing.T) {
	executable := requireLibreOffice(t)
	ctx := context.Background()
	source := filepath.Join(t.TempDir(), "Impress compatibility.pptx")
	deck, err := pptx.Create(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	defer deck.Close()
	apply := func(op pptx.Operation) pptx.Snapshot {
		t.Helper()
		before, err := deck.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		after, err := deck.Apply(ctx, before.Revision, []pptx.Operation{op})
		if err != nil || after.Revision != before.Revision+1 {
			t.Fatalf("apply PPTX operation: %v (revision %d)", err, after.Revision)
		}
		return after
	}
	imageBytes := image.NewRGBA(image.Rect(0, 0, 4, 2))
	imageBytes.SetRGBA(0, 0, color.RGBA{R: 100, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, imageBytes); err != nil {
		t.Fatal(err)
	}
	initial := pptx.Geometry{X: 914400, Y: 914400, CX: 914400, CY: 457200}
	add := func(slide int, object pptx.ObjectAddition) pptx.Snapshot {
		return apply(pptx.Operation{Slide: slide, Authoring: &pptx.SlideObjectEdit{Add: &object}})
	}
	add(1, pptx.ObjectAddition{Kind: "rectangle", Name: "QA rectangle", Text: "Rectangle witness", Geometry: initial})
	apply(pptx.Operation{Structure: &pptx.SlideStructureEdit{Append: true}})
	add(2, pptx.ObjectAddition{Kind: "textBox", Name: "QA title", Text: "Picture slide witness", Geometry: initial})
	after := add(2, pptx.ObjectAddition{Kind: "picture", Name: "QA image", Base64: base64.StdEncoding.EncodeToString(encoded.Bytes()), Geometry: initial})
	expectedShape := pptx.Geometry{X: 1828800, Y: 1371600, CX: 1371600, CY: 685800}
	expectedPicture := pptx.Geometry{X: 2743200, Y: 1371600, CX: 1828800, CY: 914400}
	for _, item := range []struct {
		slide int
		name  string
		to    pptx.Geometry
	}{
		{1, "QA rectangle", expectedShape}, {2, "QA image", expectedPicture},
	} {
		object := pptxObject(t, after.Slides[item.slide-1], item.name)
		after = apply(pptx.Operation{Slide: item.slide, Object: &pptx.ObjectEdit{ID: object.ID, Expected: object.Geometry, Geometry: item.to}})
	}
	apply(pptx.Operation{Structure: &pptx.SlideStructureEdit{Append: true}})
	apply(pptx.Operation{Structure: &pptx.SlideStructureEdit{Delete: 3}})
	apply(pptx.Operation{Order: []int{2, 1}})

	resaved := resaveWithLibreOffice(t, executable, source, "pptx:Impress MS PowerPoint 2007 XML")
	reopened, err := pptx.Open(ctx, resaved)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	state, err := reopened.Snapshot()
	if err != nil || len(state.Slides) != 2 || !slices.Contains(state.Slides[0].Runs, "Picture slide witness") ||
		!slices.Contains(state.Slides[1].Runs, "Rectangle witness") || len(state.Layouts) == 0 {
		t.Fatalf("lost slide order, text or layouts: %+v %v", state, err)
	}
	picture := pptxObject(t, state.Slides[0], "QA image")
	assertGeometry(t, picture, "picture", expectedPicture)
	assertGeometry(t, pptxObject(t, state.Slides[1], "QA rectangle"), "shape", expectedShape)
	pixels, mime, err := reopened.PicturePreview(ctx, state.Revision, 1, picture.ID)
	if err != nil || mime != "image/png" {
		t.Fatalf("lost native picture relationship: %s %v", mime, err)
	}
	decoded, err := png.Decode(bytes.NewReader(pixels))
	if err != nil || decoded.Bounds() != imageBytes.Bounds() {
		t.Fatalf("lost image dimensions: %v", err)
	}
	bounds := imageBytes.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if color.RGBAModel.Convert(decoded.At(x, y)) != imageBytes.At(x, y) {
				t.Fatalf("saved image pixel changed at %d,%d", x, y)
			}
		}
	}
	checkPresentationParts(t, resaved)

	deleted, err := reopened.Apply(ctx, state.Revision, []pptx.Operation{{Structure: &pptx.SlideStructureEdit{Delete: 1}}})
	if err != nil || len(deleted.Slides) != 1 || !slices.Contains(deleted.Slides[0].Runs, "Rectangle witness") {
		t.Fatalf("delete a slide with an Impress-resaved picture: %v", err)
	}
	assertGeometry(t, pptxObject(t, deleted.Slides[0], "QA rectangle"), "shape", expectedShape)
	checkPresentationParts(t, resaved)
}

func pptxObject(t *testing.T, slide pptx.Slide, name string) pptx.Object {
	t.Helper()
	for _, object := range slide.Objects {
		if object.Name == name {
			return object
		}
	}
	t.Fatalf("lost object %q on slide %d: %+v", name, slide.Number, slide.Objects)
	return pptx.Object{}
}

func assertGeometry(t *testing.T, got pptx.Object, kind string, want pptx.Geometry) {
	t.Helper()
	if got.Kind != kind {
		t.Fatalf("object %q changed type to %s", got.Name, got.Kind)
	}
	// Impress positions objects in hundredths of a millimetre (360 EMU).
	for _, delta := range []int64{got.Geometry.X - want.X, got.Geometry.Y - want.Y, got.Geometry.CX - want.CX, got.Geometry.CY - want.CY} {
		if delta < -360 || delta > 360 {
			t.Fatalf("%s did not preserve geometry: got %+v, wanted %+v", got.Name, got.Geometry, want)
		}
	}
}

func checkPresentationParts(t *testing.T, filename string) {
	t.Helper()
	archive, err := zip.OpenReader(filename)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	var master, theme bool
	for _, part := range archive.File {
		if strings.HasSuffix(part.Name, ".xml") {
			master = master || strings.HasPrefix(part.Name, "ppt/slideMasters/")
			theme = theme || strings.HasPrefix(part.Name, "ppt/theme/")
		}
	}
	if !master || !theme {
		t.Fatalf("missing native master=%t or theme=%t", master, theme)
	}
}
