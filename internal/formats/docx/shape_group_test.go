package docx

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"
)

const groupShapeFixture = `<wps:wsp><wps:cNvPr id="2" name="Card"/><wps:cNvSpPr/><wps:spPr><a:xfrm><a:off x="1000" y="2000"/><a:ext cx="4000" cy="5000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></wps:spPr><wps:bodyPr/></wps:wsp>`
const groupBoxFixture = `<wps:wsp><wps:cNvPr id="4" name="Summary"/><wps:cNvSpPr txBox="1"/><wps:spPr><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></wps:spPr><wps:txbx><w:txbxContent><w:p><w:r><w:t>Modern note</w:t></w:r></w:p></w:txbxContent></wps:txbx><wps:bodyPr/></wps:wsp>`
const groupRootFixture = `<wpg:cNvGrpSpPr/><wpg:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="12000" cy="10000"/><a:chOff x="500" y="1000"/><a:chExt cx="9000" cy="8000"/></a:xfrm></wpg:grpSpPr>`

func groupDrawingFixture(placement, wrap, content string) string {
	return `<w:drawing xmlns:wp="` + drawingWordNS + `" xmlns:a="` + drawingNS + `" xmlns:wpg="` + shapeGroupNS + `" xmlns:wps="` + shapeWordNS + `">` +
		`<wp:` + placement + `><wp:extent cx="12000" cy="10000"/>` + wrap + `<wp:docPr id="1" name="Overview"/>` +
		`<a:graphic><a:graphicData uri="` + shapeGroupNS + `"><wpg:wgp>` + groupRootFixture + content +
		`</wpg:wgp></a:graphicData></a:graphic></wp:` + placement + `></w:drawing>`
}

func TestShapeGroupPreviewPreservesImportedDrawingAndFallback(t *testing.T) {
	ctx := context.Background()
	content := groupShapeFixture + `<wpg:grpSp><wpg:cNvPr id="3" name="Notes"/>` + groupRootFixture + groupBoxFixture + `</wpg:grpSp>`
	drawing := groupDrawingFixture("anchor", `<wp:wrapSquare wrapText="bothSides"/>`, content)
	fallback := `<w:pict xmlns:v="` + visualMarkupNS + `"><v:group><v:rect><v:textbox><w:txbxContent><w:p><w:r><w:t>Different fallback</w:t></w:r></w:p></w:txbxContent></v:textbox></v:rect></v:group></w:pict>`
	groupRun := `<w:r><mc:AlternateContent xmlns:mc="` + markupCompatNS + `" xmlns:wordGroup="` + shapeGroupNS + `"><mc:Choice Requires="wordGroup">` +
		drawing + `</mc:Choice><mc:Fallback>` + fallback + `</mc:Fallback></mc:AlternateContent></w:r>`
	s, filename := withDocument(t, bodyXML(`<w:p><w:r><w:t>Before</w:t></w:r>`+groupRun+`</w:p>`))
	before := fileBytes(t, filename)

	v := mustSnapshot(t, s)
	textRun, objectRun := v.Blocks[0].Paragraph.Runs[0], v.Blocks[0].Paragraph.Runs[1]
	if objectRun.Object == nil || objectRun.Object.Kind != "shape" || objectRun.Object.Editable ||
		objectRun.Editable || objectRun.Object.DeleteEditable || objectRun.Object.MoveShapeUp || objectRun.Object.MoveShapeDown {
		t.Fatalf("group should stay read-only: %+v", objectRun)
	}
	preview := objectRun.Object.ShapeGroup
	expected := &ShapeGroupPreview{
		Placement: "anchor", Wrap: "wrapSquare", Fallback: true,
		Space: &ShapeGroupBounds{X: 500, Y: 1000, Width: 9000, Height: 8000},
		Members: []ShapeGroupMemberPreview{
			{Kind: "rectangle", Name: "Card", Bounds: &ShapeGroupBounds{X: 1000, Y: 2000, Width: 4000, Height: 5000}},
			{Kind: "group", Name: "Notes", Bounds: &ShapeGroupBounds{Width: 12000, Height: 10000},
				Space: &ShapeGroupBounds{X: 500, Y: 1000, Width: 9000, Height: 8000}},
			{Kind: "textbox", Name: "Summary", Depth: 1, Text: "Modern note"},
		},
	}
	if !reflect.DeepEqual(expected, preview) {
		t.Fatalf("group preview = %#v, want %#v", preview, expected)
	}
	change := Operation{Type: "replace_run_text", TargetID: textRun.ID, ExpectedText: "Before", Text: "After"}
	for _, op := range []Operation{
		{Type: "update_textbox_text", TargetID: objectRun.ID, ExpectedText: "Modern note", Text: "Not allowed"},
		{Type: "delete_rectangle", TargetID: objectRun.ID},
		{Type: "move_shape_up", TargetID: objectRun.ID},
	} {
		if _, err := s.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{change, op}}, "human"); err == nil ||
			!bytes.Equal(before, fileBytes(t, filename)) {
			t.Fatalf("group operation %s did not reject atomically", op.Type)
		}
	}
	if _, err := s.Apply(ctx, ApplyInput{SessionID: v.ID, BaseRevision: v.Revision, Operations: []Operation{change}}, "human"); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(reopened.pkg.document, []byte(groupRun)) ||
		!reflect.DeepEqual(mustSnapshot(t, reopened).Blocks[0].Paragraph.Runs[1].Object.ShapeGroup, expected) {
		t.Fatal("nearby edit altered the native group, fallback or preview")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(before, fileBytes(t, filename)) {
		t.Fatal("undo did not restore the original group document")
	}
}

func TestShapeGroupPreviewLimitsMembers(t *testing.T) {
	drawing := groupDrawingFixture("inline", "", strings.Repeat(groupShapeFixture, maxShapeGroupMembers+1))
	s, _ := withDocument(t, bodyXML(`<w:p><w:r>`+drawing+`</w:r></w:p>`))
	run := mustSnapshot(t, s).Blocks[0].Paragraph.Runs[0]
	if run.Object == nil || run.Object.ShapeGroup == nil || run.Object.ShapeGroup.Placement != "inline" ||
		!run.Object.ShapeGroup.Truncated || len(run.Object.ShapeGroup.Members) != maxShapeGroupMembers {
		t.Fatalf("inline group exceeds preview limits: %+v", run.Object)
	}
}
