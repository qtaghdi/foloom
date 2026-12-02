package docx

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"
)

const smartArtTestDrawing = `<w:r xmlns:wp="` + drawingWordNS + `" xmlns:a="` + drawingNS +
	`" xmlns:dgm="` + diagramNS + `" xmlns:r="` + officeRelNS + `"><w:drawing><wp:inline><a:graphic><a:graphicData uri="` + diagramNS +
	`"><dgm:relIds r:dm="data" r:lo="layout"/></a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`

const smartArtDataStart = `<dgm:dataModel xmlns:dgm="` + diagramNS + `" xmlns:a="` + drawingNS + `"><dgm:ptLst>`

func TestSmartArtReadsSemanticLabelsAndPreservesParts(t *testing.T) {
	ctx := context.Background()
	for _, mode := range []string{"local", "external"} {
		t.Run(mode, func(t *testing.T) {
			_, filename := createTest(t)
			target := `Target="diagrams/data1.xml"`
			if mode == "external" {
				target = `Target="https://example.invalid/data1.xml" TargetMode="External"`
			}
			data := smartArtDataStart + `
<dgm:pt modelId="1"><dgm:prSet phldrT="[Text]"/><dgm:t><a:p><a:r><a:t>첫</a:t></a:r><a:br/><a:r><a:t>항목</a:t></a:r></a:p></dgm:t></dgm:pt>
<dgm:pt modelId="2" type="pres"><dgm:t><a:p><a:r><a:t>Duplicate display label</a:t></a:r></a:p></dgm:t></dgm:pt>
<dgm:pt modelId="3" type="node"><dgm:prSet phldr="1"/><dgm:t><a:p><a:r><a:t>Placeholder</a:t></a:r></a:p></dgm:t></dgm:pt>
<dgm:pt modelId="4" type="asst"><dgm:t><a:p><a:r><a:t>Assistant</a:t></a:r></a:p></dgm:t></dgm:pt>
</dgm:ptLst></dgm:dataModel>`
			rewritePackage(t, filename, func(name string, content []byte) []byte {
				switch name {
				case "word/document.xml":
					return []byte(bodyXML(`<w:p><w:r><w:t>before</w:t></w:r></w:p><w:p>` + smartArtTestDrawing + `</w:p>`))
				case "[Content_Types].xml":
					return []byte(strings.Replace(string(content), "</Types>", `<Override PartName="/word/diagrams/data1.xml" ContentType="`+diagramDataContentType+`"/></Types>`, 1))
				default:
					return content
				}
			}, map[string][]byte{
				documentRelationships: []byte(`<Relationships xmlns="` + packageRelNS +
					`"><Relationship Id="data" Type="` + officeRelNS + `/diagramData" ` + target +
					`/><Relationship Id="layout" Type="` + officeRelNS + `/diagramLayout" Target="diagrams/layout1.xml"/></Relationships>`),
				"word/diagrams/data1.xml":   []byte(data),
				"word/diagrams/layout1.xml": []byte(`<otherLayout>Opaque layout data</otherLayout>`),
			})
			session, err := Open(ctx, filename)
			if err != nil {
				t.Fatal(err)
			}
			original := session.pkg
			v := mustSnapshot(t, session)
			diagram := v.Blocks[1].Paragraph.Runs[0].Object
			if diagram == nil || diagram.Kind != "smartart" || diagram.Editable {
				t.Fatal("SmartArt is a read-only preview")
			}
			if mode == "external" {
				if diagram.SmartArt != nil {
					t.Fatal("an external relationship must not project a package part")
				}
				return
			}
			if diagram.SmartArt == nil || !reflect.DeepEqual(diagram.SmartArt.Items, []string{"첫 항목", "Assistant"}) || diagram.SmartArt.Truncated {
				t.Fatalf("unexpected semantic labels: %+v", diagram.SmartArt)
			}
			first := v.Blocks[0].Paragraph.Runs[0]
			if _, err := session.Apply(ctx, batch(v, "replace_run_text", first, "after"), "human"); err != nil {
				t.Fatal(err)
			}
			for _, part := range original.parts {
				if part.header.Name != "word/document.xml" &&
					!bytes.Equal(part.data, session.pkg.partData(part.header.Name, nil)) {
					t.Fatalf("editing body changed %s", part.header.Name)
				}
			}
		})
	}
}

func TestSmartArtPreviewLimitsTextAndPointCount(t *testing.T) {
	point := `<dgm:pt><dgm:t><a:p><a:r><a:t>` + strings.Repeat("가", 100) + `</a:t></a:r></a:p></dgm:t></dgm:pt>`
	result := previewSmartArt([]byte(smartArtDataStart + strings.Repeat(point, maxSmartArtItems+1) + "</dgm:ptLst></dgm:dataModel>"))
	if result == nil || !result.Truncated || len(result.Items) != maxSmartArtItems ||
		result.Items[0] != strings.Repeat("가", 85)+"…" {
		t.Fatalf("preview did not truncate whole Korean characters and excess labels: %+v", result)
	}
}

func TestSmartArtProjectsParentConnectionsAndSiblingOrder(t *testing.T) {
	data := smartArtDataStart + `
<dgm:pt modelId="B"><dgm:t><a:p><a:r><a:t>Second</a:t></a:r></a:p></dgm:t></dgm:pt>
<dgm:pt modelId="doc" type="doc"/>
<dgm:pt modelId="P" type="pres"><dgm:t><a:p><a:r><a:t>Rendered copy</a:t></a:r></a:p></dgm:t></dgm:pt>
<dgm:pt modelId="C" type="asst"><dgm:t><a:p><a:r><a:t>Assistant</a:t></a:r></a:p></dgm:t></dgm:pt>
<dgm:pt modelId="A"><dgm:t><a:p><a:r><a:t>First</a:t></a:r></a:p></dgm:t></dgm:pt>
<dgm:pt modelId="Blank"/>
</dgm:ptLst><dgm:cxnLst>
<dgm:cxn modelId="c1" type="parOf" srcId="doc" destId="B" srcOrd="9" destOrd="0"/>
<dgm:cxn modelId="c2" type="presOf" srcId="B" destId="P" srcOrd="0" destOrd="0"/>
<dgm:cxn modelId="c3" type="parOf" srcId="A" destId="C" srcOrd="0" destOrd="0"/>
<dgm:cxn modelId="c4" srcId="doc" destId="A" srcOrd="1" destOrd="0"/>
<dgm:cxn modelId="c5" srcId="B" destId="Blank" srcOrd="0" destOrd="0"/>
</dgm:cxnLst></dgm:dataModel>`
	diagram := previewSmartArt([]byte(data))
	if diagram == nil || !reflect.DeepEqual(diagram.Items, []string{"First", "Assistant", "Second"}) ||
		!reflect.DeepEqual(diagram.Parents, []int{-1, 0, -1}) || diagram.Truncated {
		t.Fatalf("unexpected logical tree: %+v", diagram)
	}
	for _, test := range []struct{ label, old, new string }{
		{"duplicate sibling order", `srcOrd="9"`, `srcOrd="1"`},
		{"malformed sibling order", `srcOrd="9"`, `srcOrd="-9"`},
		{"dangling reference", `destId="B"`, `destId="missing"`},
		{"duplicate logical parent", `destId="B"`, `destId="A"`},
		{"disconnected cycle", `srcId="doc" destId="A"`, `srcId="C" destId="A"`},
		{"blank internal node", `srcId="A" destId="C"`, `srcId="Blank" destId="C"`},
	} {
		t.Run(test.label, func(t *testing.T) {
			malformed := strings.Replace(data, test.old, test.new, 1)
			snapshot := previewSmartArt([]byte(malformed))
			if snapshot == nil || len(snapshot.Parents) != 0 ||
				!reflect.DeepEqual(snapshot.Items, []string{"Second", "Assistant", "First"}) {
				t.Fatalf("invalid graph should preserve plain label preview: %+v", snapshot)
			}
		})
	}
}

func TestBasicProcessEditsMatchedLogicalAndCachedLabels(t *testing.T) {
	ctx := context.Background()
	dataPart, drawPart, layoutPart := "word/diagrams/data1.xml", "word/diagrams/drawing1.xml", "word/diagrams/layout1.xml"
	for _, mode := range []string{"valid", "mismatch", "shared", "shared cache", "large layout", "large drawing"} {
		t.Run(mode, func(t *testing.T) {
			_, filename := createTest(t)
			const label = "Plan"
			cached := label
			if mode == "mismatch" {
				cached = "Stale"
			}
			presentation := smartArtTestDrawing
			if mode == "shared" {
				presentation += smartArtTestDrawing
			}
			data := strings.Replace(smartArtDataStart, "><dgm:ptLst>", ` xmlns:dsp="`+smartArtDrawingNS+`"><dgm:ptLst>`, 1) +
				`<dgm:pt modelId="doc" type="doc"/><dgm:pt modelId="item"><dgm:t><a:p><a:r><a:t>` + label + `</a:t></a:r></a:p></dgm:t></dgm:pt>` +
				`<dgm:pt modelId="render" type="pres"><dgm:prSet presAssocID="item"/></dgm:pt></dgm:ptLst><dgm:cxnLst>` +
				`<dgm:cxn type="parOf" srcId="doc" destId="item" srcOrd="0"/><dgm:cxn type="presOf" srcId="item" destId="render"/>` +
				`</dgm:cxnLst><dgm:extLst><a:ext><dsp:dataModelExt relId="draw"/></a:ext></dgm:extLst></dgm:dataModel>`
			if mode == "shared cache" {
				data = strings.Replace(data, "</dgm:cxnLst>", `<dgm:cxn type="presOf" srcId="other" destId="render"/></dgm:cxnLst>`, 1)
			}
			layout := `<dgm:layoutDef xmlns:dgm="` + diagramNS + `" uniqueId="` + smartArtProcessLayout + `"/>`
			drawing := `<dsp:drawing xmlns:dsp="` + smartArtDrawingNS + `" xmlns:a="` + drawingNS + `"><dsp:spTree><dsp:sp modelId="render"><dsp:txBody><a:p><a:r><a:t>` + cached + `</a:t></a:r></a:p></dsp:txBody></dsp:sp></dsp:spTree></dsp:drawing>`
			switch mode {
			case "large layout":
				layout = strings.Repeat(" ", maxSmartArtPartBytes) + layout
			case "large drawing":
				drawing = strings.Repeat(" ", maxSmartArtPartBytes) + drawing
			}
			override := func(name, contentType string) string {
				return `<Override PartName="/` + name + `" ContentType="` + contentType + `"/>`
			}
			rewritePackage(t, filename, func(name string, content []byte) []byte {
				switch name {
				case "word/document.xml":
					return []byte(bodyXML("<w:p>" + presentation + "</w:p>"))
				case "[Content_Types].xml":
					return []byte(strings.Replace(string(content), "</Types>", override(dataPart, diagramDataContentType)+override(drawPart, smartArtDrawingType)+override(layoutPart, smartArtLayoutType)+"</Types>", 1))
				default:
					return content
				}
			}, map[string][]byte{
				documentRelationships: []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="data" Type="` + officeRelNS + `/diagramData" Target="diagrams/data1.xml"/>` +
					`<Relationship Id="layout" Type="` + officeRelNS + `/diagramLayout" Target="diagrams/layout1.xml"/>` +
					`<Relationship Id="draw" Type="` + smartArtDrawingRel + `" Target="diagrams/drawing1.xml"/></Relationships>`),
				dataPart:   []byte(data),
				layoutPart: []byte(layout),
				drawPart:   []byte(drawing),
			})
			session, err := Open(ctx, filename)
			if err != nil {
				t.Fatal(err)
			}
			before := fileBytes(t, filename)
			snapshot := mustSnapshot(t, session)
			run := snapshot.Blocks[0].Paragraph.Runs[0]
			index := 1
			input := ApplyInput{SessionID: snapshot.ID, BaseRevision: snapshot.Revision, Operations: []Operation{{Type: "update_smartart_text", TargetID: run.ID, SmartArtItem: &index, ExpectedText: label, Text: "Review & approve"}}}
			changed, err := session.Apply(ctx, input, "human")
			if mode != "valid" {
				if err == nil || len(run.Object.SmartArt.EditableItems) != 0 || !bytes.Equal(before, fileBytes(t, filename)) {
					t.Fatal("ambiguous diagram was changed")
				}
				return
			}
			if err != nil || !reflect.DeepEqual(run.Object.SmartArt.EditableItems, []int{1}) || changed.Blocks[0].Paragraph.Runs[0].Object.SmartArt.Items[0] != "Review & approve" {
				t.Fatalf("SmartArt edit failed: %v", err)
			}
			for _, name := range []string{dataPart, drawPart} {
				if !bytes.Contains(session.pkg.partData(name, nil), []byte("Review &amp; approve")) {
					t.Fatalf("%s did not save the synchronized label", name)
				}
			}
			historyRestore(t, session, "undo")
			if !bytes.Equal(before, fileBytes(t, filename)) {
				t.Fatal("SmartArt undo changed package bytes")
			}
		})
	}
}
