package pptx

import (
	"archive/zip"
	"bytes"
	"math"
	"reflect"
	"strings"
	"testing"
)

const geometryShape = `<p:sp>
<p:nvSpPr><p:cNvPr id="9" name="Slide Shape"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>
<p:spPr><draw:xfrm rot="123"><draw:off data-note="x = 'ignored'" y = "+20" x = '-10' /><draw:ext cy='40' cx="30"/></draw:xfrm><draw:prstGeom prst="rect"/></p:spPr>
<p:txBody><draw:p><draw:r><draw:t>Unchanged &amp; 유지</draw:t></draw:r></draw:p></p:txBody></p:sp>`

const geometryPicture = `<p:pic>
<p:nvPicPr><p:cNvPr id="10" name="Slide Picture"/><p:cNvPicPr><draw:picLocks noChangeAspect="true"/></p:cNvPicPr><p:nvPr/></p:nvPicPr>
<p:blipFill><draw:blip r:embed="rIdPicture"/><draw:srcRect l="1000"/></p:blipFill>
<p:spPr><draw:xfrm flipH="1"><draw:off x="50" y="60"/><draw:ext cx="70" cy="140"/></draw:xfrm></p:spPr>
</p:pic>`

func slideWithObjects(objects string) string {
	return `<p:sld xmlns:p="` + presentationNS + `" xmlns:draw="` + drawingNS + `" xmlns:r="` + officeRelNS +
		`" xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"><p:cSld><p:spTree>` +
		objects + `</p:spTree></p:cSld></p:sld>`
}

func TestObjectGeometryOnlyReplacesAffectedAttributeValues(t *testing.T) {
	source := slideWithObjects(geometryShape + geometryPicture)
	objects, err := scanSlideObjects([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	want := []Object{
		{ID: 9, Name: "Slide Shape", Kind: "shape", Geometry: Geometry{X: -10, Y: 20, CX: 30, CY: 40}},
		{ID: 10, Name: "Slide Picture", Kind: "picture", Geometry: Geometry{X: 50, Y: 60, CX: 70, CY: 140}, AspectLocked: true},
	}
	if len(objects) != 2 || objects[0].Object != want[0] || objects[1].Object != want[1] {
		t.Fatalf("geometry scan = %#v", objects)
	}

	shape, err := geometryEdits(objects[0], Geometry{X: -15, Y: 20, CX: 90, CY: 40})
	if err != nil {
		t.Fatal(err)
	}
	picture, err := geometryEdits(objects[1], Geometry{X: 50, Y: 165, CX: 35, CY: 70})
	if err != nil {
		t.Fatal(err)
	}
	const slidePath = "ppt/slides/slide1.xml"
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	for name, contents := range map[string]string{slidePath: source, "ppt/notesSlides/notesSlide1.xml": "preserved notes"} {
		part, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(contents)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	runs, err := scanSlide([]byte(source))
	if err != nil || len(runs) != 1 {
		t.Fatalf("slide text scan = %#v, %v", runs, err)
	}
	runs[0].text = "Changed <&> 수정"
	updated, err := rewrite(buffer.Bytes(), map[string][]textRun{slidePath: append(append(shape, picture...), runs...)})
	if err != nil {
		t.Fatal(err)
	}
	base, _ := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
	result, err := zip.NewReader(bytes.NewReader(updated), int64(len(updated)))
	if err != nil {
		t.Fatal(err)
	}
	expected := strings.NewReplacer(
		"x = '-10'", "x = '-15'", `cx="30"`, `cx="90"`, `y="60"`, `y="165"`,
		`cx="70" cy="140"`, `cx="35" cy="70"`, "Unchanged &amp; 유지", "Changed &lt;&amp;&gt; 수정",
	).Replace(source)
	for _, file := range result.File {
		content, err := readPart(file, 4<<20)
		if err != nil {
			t.Fatal(err)
		}
		if file.Name == slidePath {
			if string(content) != expected {
				t.Fatalf("unrelated XML changed:\n%s\nwant:\n%s", content, expected)
			}
			objects, err := scanSlideObjects(content)
			if err != nil || len(objects) != 2 || objects[0].Geometry != (Geometry{-15, 20, 90, 40}) ||
				objects[1].Geometry != (Geometry{50, 165, 35, 70}) {
				t.Fatalf("saved coordinates = %#v, %v", objects, err)
			}
		} else {
			var originalHeader zip.FileHeader
			for _, original := range base.File {
				if original.Name == file.Name {
					originalHeader = original.FileHeader
				}
			}
			if string(content) != "preserved notes" || !reflect.DeepEqual(file.FileHeader, originalHeader) {
				t.Fatal("unrelated notes part changed")
			}
		}
	}
}

func TestObjectGeometryOmitsAmbiguousOrUnsupportedObjects(t *testing.T) {
	valid := geometryPicture
	cases := map[string]string{
		"group":             `<p:grpSp>` + geometryShape + `</p:grpSp>`,
		"alternative":       `<mc:AlternateContent><mc:Choice Requires="draw">` + geometryShape + `</mc:Choice></mc:AlternateContent>`,
		"placeholder":       strings.Replace(geometryShape, "<p:nvPr/>", "<p:nvPr><p:ph/></p:nvPr>", 1),
		"locked":            strings.Replace(geometryShape, "<p:cNvSpPr/>", `<p:cNvSpPr><draw:spLocks noMove="1"/></p:cNvSpPr>`, 1),
		"repeated property": strings.Replace(geometryShape, "</p:spPr>", "</p:spPr><p:spPr/>", 1),
		"zero extent":       strings.Replace(geometryShape, `cx="30"`, `cx="0"`, 1),
		"unit suffix":       strings.Replace(geometryShape, "x = '-10'", "x = '1in'", 1),
		"duplicate ID":      geometryShape + `<p:grpSp>` + geometryShape + `</p:grpSp>`,
	}
	for name, unsupported := range cases {
		t.Run(name, func(t *testing.T) {
			found, err := scanSlideObjects([]byte(slideWithObjects(unsupported + valid)))
			if err != nil || len(found) != 1 || found[0].ID != 10 {
				t.Fatalf("scan = %#v, %v", found, err)
			}
		})
	}
}

func TestObjectGeometryHonorsCoordinateLimitsAndAspectLock(t *testing.T) {
	objects, err := scanSlideObjects([]byte(slideWithObjects(geometryPicture)))
	if err != nil || len(objects) != 1 {
		t.Fatalf("scan = %#v, %v", objects, err)
	}
	object := objects[0]
	for _, geometry := range []Geometry{
		{X: math.MinInt32 - 1, Y: 60, CX: 70, CY: 140},
		{X: 50, Y: math.MaxInt32 + 1, CX: 70, CY: 140},
		{X: 50, Y: 60, CX: 0, CY: 0},
		{X: 50, Y: 60, CX: 70, CY: 141},
	} {
		if _, err := geometryEdits(object, geometry); err == nil {
			t.Fatalf("unexpectedly accepted %#v", geometry)
		}
	}
	if edits, err := geometryEdits(object, object.Geometry); err != nil || len(edits) != 0 {
		t.Fatalf("no-op edits = %#v, %v", edits, err)
	}
	if edits, err := geometryEdits(object, Geometry{X: math.MinInt32, Y: math.MaxInt32, CX: 70, CY: 140}); err != nil || len(edits) != 2 {
		t.Fatalf("move-only edits = %#v, %v", edits, err)
	}
}
