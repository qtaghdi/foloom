package pptx

import (
	"strings"
	"testing"
)

func TestImportedPicturePreviewUsesInternalCropAndRotation(t *testing.T) {
	const picture = `<deck:pic><deck:nvPicPr><deck:cNvPr id="5" name="Crop"/><deck:cNvPicPr/><deck:nvPr/></deck:nvPicPr><deck:blipFill><draw:blip rel:embed="rId2"/><draw:srcRect l="36000" r="36000" t="10000" b="10000"/><draw:stretch/></deck:blipFill><deck:spPr><draw:xfrm rot="1350000"><draw:off x="9000" y="8000"/><draw:ext cx="420000" cy="380000"/></draw:xfrm><draw:prstGeom prst="rect"><draw:avLst/></draw:prstGeom><draw:noFill/><draw:ln w="0"><draw:noFill/></draw:ln></deck:spPr></deck:pic>`
	for _, test := range []struct {
		name, markup string
		supported    bool
	}{
		{"ordinary cropped picture", picture, true},
		{"tile mode", strings.Replace(picture, "<draw:stretch/>", "<draw:tile/>", 1), false},
		{"external source", strings.Replace(picture, "rel:embed", "rel:link", 1), false},
		{"compressed source", strings.Replace(picture, `rel:embed="rId2"`, `rel:embed="rId2" cstate="screen"`, 1), true},
		{"crop beyond complete width", strings.Replace(picture, `r="36000"`, `r="65000"`, 1), false},
		{"image flips", strings.Replace(picture, `rot="1350000"`, `rot="1350000" flipV="1"`, 1), false},
		{"visible outline", strings.Replace(picture, `ln w="0"`, `ln w="9525"`, 1), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := []byte(`<deck:sld xmlns:deck="` + presentationNS + `" xmlns:draw="` + drawingNS + `" xmlns:rel="` + officeRelNS + `"><deck:cSld><deck:spTree>` + test.markup + `</deck:spTree></deck:cSld></deck:sld>`)
			tree, err := inspectAuthoringTree(data)
			if err != nil {
				t.Fatal(err)
			}
			objects, err := scanSlideObjects(data)
			if err != nil || len(objects) != 1 {
				t.Fatalf("bad fixture: %v, %+v", err, objects)
			}
			tree.attach(objects)
			authoring := objects[0].Authoring
			tree.attachPreview(objects, nil)
			obj := objects[0]
			if !test.supported {
				if obj.Preview != nil || obj.pictureRelationship != "" {
					t.Fatalf("unsupported picture got a preview: %+v", obj)
				}
				return
			}
			if obj.Preview == nil || obj.Preview.Kind != "picture" ||
				obj.Preview.Crop != [4]int{36000, 10000, 36000, 10000} || obj.Preview.Rotation != 1350000 ||
				obj.pictureRelationship != "rId2" || obj.Authoring != authoring {
				t.Fatalf("unexpected picture metadata: %+v, %+v", obj, obj.Preview)
			}
		})
	}
}
