package pptx

import (
	"strings"
	"testing"
)

func TestNestedGroupPreviewProjectsOnlySupportedMembers(t *testing.T) {
	const outer = `<deck:grpSp><deck:nvGrpSpPr><deck:cNvPr id="15" name="Outer"/><deck:cNvGrpSpPr/><deck:nvPr/></deck:nvGrpSpPr><deck:grpSpPr><draw:xfrm><draw:off x="400000" y="600000"/><draw:ext cx="1500000" cy="1000000"/><draw:chOff x="50000" y="60000"/><draw:chExt cx="1000000" cy="1000000"/></draw:xfrm></deck:grpSpPr>`
	const inner = `<deck:grpSp><deck:nvGrpSpPr><deck:cNvPr id="16" name="Inner"/><deck:cNvGrpSpPr/><deck:nvPr/></deck:nvGrpSpPr><deck:grpSpPr><draw:xfrm><draw:off x="100000" y="120000"/><draw:ext cx="1000000" cy="800000"/><draw:chOff x="0" y="0"/><draw:chExt cx="500000" cy="400000"/></draw:xfrm></deck:grpSpPr>`
	for _, check := range []struct {
		name, group string
		want        int
	}{
		{"translated with nonuniform scale", outer, 1},
		{"rotated group", strings.Replace(outer, "<draw:xfrm>", `<draw:xfrm rot="360000">`, 1), 0},
		{"invalid coordinate space", strings.Replace(outer, `<draw:chExt cx="1000000"`, `<draw:chExt cx="0"`, 1), 0},
		{"hidden outer group", strings.Replace(outer, `name="Outer"`, `name="Outer" hidden="1"`, 1), 0},
		{"duplicate child ID", strings.Replace(outer, `id="15"`, `id="6"`, 1), 0},
	} {
		t.Run(check.name, func(t *testing.T) {
			data := []byte(`<deck:sld xmlns:deck="` + presentationNS + `" xmlns:draw="` + drawingNS + `"><deck:cSld><deck:spTree>` +
				check.group + inner + importedPlainShape + `</deck:grpSp></deck:grpSp></deck:spTree></deck:cSld></deck:sld>`)
			runs, err := scanSlide(data)
			if err != nil || len(runs) != 1 {
				t.Fatalf("bad text fixture: %v", err)
			}
			editable, err := scanSlideObjects(data)
			if err != nil || len(editable) != 0 {
				t.Fatalf("group acquired writable geometry: %+v, %v", editable, err)
			}
			objects, _, err := scanGroupedPreviews(data, runs)
			if err != nil || len(objects) != check.want {
				t.Fatalf("unexpected visuals: %+v, %v", objects, err)
			}
			if check.want != 0 {
				object := objects[0]
				if object.ID != 6 || object.Layer <= 0 || object.GroupScale != [2]float64{3, 2} ||
					object.Geometry != (Geometry{X: 502000, Y: 676000, CX: 1260000, CY: 760000}) ||
					object.Authoring != nil || object.Preview == nil || object.Preview.Run != 1 {
					t.Fatalf("invalid transformed appearance: %+v, %+v", object, object.Preview)
				}
			}
		})
	}
}
