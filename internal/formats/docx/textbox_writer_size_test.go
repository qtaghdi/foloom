package docx

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

// The two size representations differ by the rounding used by Writer's
// native drawing coordinates and its VML fallback. Both enclose the same text.
const writerInlineBox = `<w:p xmlns:mc="` + markupCompatNS + `" xmlns:wp="` + drawingWordNS + `" xmlns:wps="` + shapeWordNS + `" xmlns:a="` + drawingNS + `" xmlns:v="` + visualMarkupNS + `" xmlns:o="` + officeVMLNS + `">
<w:r><mc:AlternateContent><mc:Choice Requires="wps"><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0">
<wp:extent cx="3175000" cy="762000"/><wp:effectExtent l="114935" t="0" r="114935" b="0"/><wp:docPr id="5" name="Box 5"/>
<a:graphic><a:graphicData uri="` + shapeWordNS + `"><wps:wsp><wps:cNvSpPr/>
<wps:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="3174840" cy="762120"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/><a:ln w="0"><a:noFill/></a:ln></wps:spPr>
<wps:style><a:lnRef idx="0"/><a:fillRef idx="0"/><a:effectRef idx="0"/><a:fontRef idx="minor"/></wps:style>
<wps:txbx><w:txbxContent><w:p><w:r><w:t xml:space="preserve">Writer box </w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>한글</w:t></w:r></w:p></w:txbxContent></wps:txbx>
<wps:bodyPr anchor="t"><a:noAutofit/></wps:bodyPr></wps:wsp></a:graphicData></a:graphic></wp:inline></w:drawing></mc:Choice>
<mc:Fallback><w:pict><v:rect id="shape_0" stroked="f" o:allowincell="t" style="width:249.95pt;height:59.95pt;mso-wrap-style:square;v-text-anchor:top">
<v:fill o:detectmouseclick="t" on="false"/><v:stroke color="#3465a4" joinstyle="round" endcap="flat"/>
<v:textbox><w:txbxContent><w:p><w:r><w:t xml:space="preserve">Writer box </w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>한글</w:t></w:r></w:p></w:txbxContent></v:textbox>
</v:rect></w:pict></mc:Fallback></mc:AlternateContent></w:r></w:p>`

func testWriterBoxResizeInput(view Snapshot, position int, size *TextBoxSizeEdit) ApplyInput {
	run := view.Blocks[position].Paragraph.Runs[0]
	return ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{
		{Type: "resize_textbox", TargetID: run.ID, TextBoxSize: size},
	}}
}

func TestWriterCompatibleTextBoxResizePreservesBothRepresentations(t *testing.T) {
	const surrounding = `<w:p><w:r><w:t>Nearby text</w:t></w:r></w:p>`
	session, path := withDocument(t, bodyXML(writerInlineBox+surrounding))
	ctx := context.Background()
	original := fileBytes(t, path)
	before := session.pkg
	view := mustSnapshot(t, session)
	object := view.Blocks[0].Paragraph.Runs[0].Object
	if object == nil || object.TextBoxSize == nil || *object.TextBoxSize != (TextBoxSizeEdit{3175000, 762000}) || object.DeleteEditable {
		t.Fatalf("unexpected native text box: %+v", object)
	}
	size := TextBoxSizeEdit{3556000, 1066800}
	input := testWriterBoxResizeInput(view, 0, &size)
	saved, err := session.Apply(ctx, input, "human")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(`cx="3175000" cy="762000"`, `cx="3556000" cy="1066800"`,
		`cx="3174840" cy="762120"`, `cx="3556000" cy="1066800"`,
		"width:249.95pt;height:59.95pt", "width:280.0000pt;height:84.0000pt").Replace(string(before.document))
	if string(session.pkg.document) != want {
		t.Fatalf("unexpected DOCX change:\n%s\nwanted:\n%s", session.pkg.document, want)
	}
	if saved.Revision != view.Revision+1 || saved.Blocks[0].Paragraph.Runs[0].Object.TextBoxSize == nil ||
		*saved.Blocks[0].Paragraph.Runs[0].Object.TextBoxSize != size {
		t.Fatal("saved dimensions did not project")
	}
	for _, part := range before.parts {
		name := part.header.Name
		if name != "word/document.xml" && !bytes.Equal(part.data, session.pkg.partData(name, nil)) {
			t.Fatalf("unrelated part changed: %s", name)
		}
	}
	edited := fileBytes(t, path)
	if _, err := session.Apply(ctx, input, "ai"); !errors.Is(err, ErrRevisionConflict) || !bytes.Equal(edited, fileBytes(t, path)) {
		t.Fatal("stale request changed the saved box")
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	again := mustSnapshot(t, reopened)
	if object := again.Blocks[0].Paragraph.Runs[0].Object; object == nil || object.TextBoxSize == nil || *object.TextBoxSize != size {
		t.Fatalf("reopen lost resized box: %+v", object)
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, path)) {
		t.Fatal("undo did not restore the exact compatibility pair")
	}
}

func TestWriterCompatibleTextBoxRejectsUncertainGeometry(t *testing.T) {
	for name, change := range map[string][2]string{
		"different fallback dimensions":  {"width:249.95pt", "width:180pt"},
		"different DrawingML dimensions": {"3174840", "2704840"},
		"scaled text":                    {"noAutofit", "normAutofit"},
		"floating fallback":              {"width:249.95pt", "position:absolute;width:249.95pt"},
		"duplicate width":                {"width:249.95pt", "width:249.95pt;width:249.94pt"},
		"changed alternate words":        {"<w:t>한글</w:t></w:r></w:p></w:txbxContent></v:textbox>", "<w:t>다른 값</w:t></w:r></w:p></w:txbxContent></v:textbox>"},
		"fixed frame lock":               {"<wps:cNvSpPr/>", `<wps:cNvSpPr><a:spLocks noResize="1"/></wps:cNvSpPr>`},
		"shape effects":                  {"l=\"114935\"", "l=\"21000\""},
		"float frame":                    {"<wp:inline distT", "<wp:inline wp-relativeHeight=\"5\" distT"},
		"unrepresentable outer":          {"cy=\"762000\"", "cy=\"12066\""},
	} {
		t.Run(name, func(t *testing.T) {
			body := strings.Replace(writerInlineBox, change[0], change[1], 1)
			session, path := withDocument(t, bodyXML(body))
			view := mustSnapshot(t, session)
			if object := view.Blocks[0].Paragraph.Runs[0].Object; object != nil && object.TextBoxSize != nil {
				t.Fatalf("unsafe shape advertises size controls: %+v", object)
			}
			before := fileBytes(t, path)
			size := TextBoxSizeEdit{3556000, 1066800}
			if _, err := session.Apply(context.Background(), testWriterBoxResizeInput(view, 0, &size), "ai"); err == nil ||
				!bytes.Equal(before, fileBytes(t, path)) || mustSnapshot(t, session).Revision != view.Revision {
				t.Fatal("unsupported native text box resize wrote data")
			}
		})
	}
}
