package pptx

import (
	"strings"
	"testing"
)

const importedPlainShape = `<deck:sp><deck:nvSpPr><deck:cNvPr id="6" name="External"/><deck:cNvSpPr txBox="1"/><deck:nvPr/></deck:nvSpPr>
<deck:spPr><draw:xfrm><draw:off x="9000" y="8000"/><draw:ext cx="420000" cy="380000"/></draw:xfrm><draw:prstGeom prst="rect"><draw:avLst/></draw:prstGeom>
<draw:solidFill><draw:srgbClr val="f2c791"/></draw:solidFill><draw:ln w="19050"><draw:solidFill><draw:srgbClr val="186654"/></draw:solidFill></draw:ln></deck:spPr>
<deck:style><draw:lnRef idx="0"/><draw:fillRef idx="0"/><draw:effectRef idx="0"/><draw:fontRef idx="minor"/></deck:style>
<deck:txBody><draw:bodyPr anchor="ctr" wrap="none" lIns="10000" rIns="20000"><draw:noAutofit/></draw:bodyPr>
<draw:lstStyle/><draw:p><draw:pPr algn="r"/><draw:r><draw:rPr sz="2500" b="1" i="0" lang="en-US"><draw:solidFill><draw:srgbClr val="871955"/></draw:solidFill><draw:latin typeface="Arial"/></draw:rPr><draw:t>External &amp; plain</draw:t></draw:r></draw:p></deck:txBody></deck:sp>`

func TestImportedPlainShapePreviewIsIndependentOfAuthoring(t *testing.T) {
	for _, check := range []struct {
		name     string
		xml      string
		expected string
	}{
		{"rgb direct plus inert references", importedPlainShape, "textBox"},
		{"unlabelled ellipse", strings.NewReplacer(
			`prst="rect"`, `prst="ellipse"`, ` txBox="1"`, "", `<deck:txBody>`, `<!--<deck:txBody>`, `</deck:txBody>`, `</deck:txBody>-->`,
		).Replace(importedPlainShape), "ellipse"},
		{"theme resolved externally", strings.Replace(importedPlainShape, `fillRef idx="0"`, `fillRef idx="1"`, 1), ""},
		{"tinted color", strings.Replace(importedPlainShape, `val="f2c791"/>`, `val="f2c791"><draw:tint val="90000"/></draw:srgbClr>`, 1), ""},
		{"rotated", strings.Replace(importedPlainShape, `<draw:xfrm>`, `<draw:xfrm rot="500000">`, 1), ""},
		{"hidden", strings.Replace(importedPlainShape, `name="External"`, `name="External" hidden="1"`, 1), ""},
		{"complex paragraphs", strings.Replace(importedPlainShape, `</deck:txBody>`, `<draw:p/></deck:txBody>`, 1), ""},
	} {
		t.Run(check.name, func(t *testing.T) {
			data := []byte(`<deck:sld xmlns:deck="` + presentationNS + `" xmlns:draw="` + drawingNS + `"><deck:cSld><deck:spTree>` + check.xml + `</deck:spTree></deck:cSld></deck:sld>`)
			objects, err := scanSlideObjects(data)
			if err != nil || len(objects) != 1 {
				t.Fatalf("cannot inspect shape geometry: %v, %+v", err, objects)
			}
			tree, err := inspectAuthoringTree(data)
			if err != nil {
				t.Fatal(err)
			}
			runs, err := scanSlide(data)
			if err != nil {
				t.Fatal(err)
			}
			tree.attach(objects)
			tree.attachPreview(objects, runs, data)
			got := objects[0].Preview
			if check.expected == "" {
				if got != nil {
					t.Fatalf("unresolved object got a visual preview: %+v", got)
				}
				return
			}
			if got == nil || got.Kind != check.expected || got.Fill != "#F2C791" || got.Stroke != "#186654" || got.StrokeWidth != 19050 {
				t.Fatalf("wrong shape appearance: %+v", got)
			}
			if objects[0].Authoring != nil {
				t.Fatal("visual support changed authoring permission")
			}
			if check.expected == "ellipse" {
				if got.Run != 0 {
					t.Fatal("empty shape acquired a text run")
				}
				return
			}
			if got.Run != 1 || runs[0].text != "External & plain" || got.TextColor != "#871955" || got.Text != (TextStyle{Size: 25, Bold: true}) ||
				got.FontFamily != "Arial" || got.Insets != [4]int{10000, 45720, 20000, 45720} ||
				got.Horizontal != "end" || got.Vertical != "center" || !got.NoWrap {
				t.Fatalf("wrong text appearance: %+v", got)
			}
		})
	}
}
