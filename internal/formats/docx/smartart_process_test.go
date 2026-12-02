package docx

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func syntheticBasicProcess(t *testing.T) *localSmartArt {
	t.Helper()
	var points, edges, shapes strings.Builder
	id := func(value int) string {
		return fmt.Sprintf("{%08X-0000-4000-8000-000000000000}", value)
	}
	point := func(number int, attrs, children string) {
		fmt.Fprintf(&points, `<dgm:pt modelId="%s"%s>%s</dgm:pt>`, id(number), attrs, children)
	}
	presentation := func(number, owner, idx, count int, name, style string) {
		point(number, ` type="pres"`, fmt.Sprintf(`<dgm:prSet presAssocID="%s" presName="%s" presStyleIdx="%d" presStyleCnt="%d" presStyleLbl="%s"/>`,
			id(owner), name, idx, count, style))
	}
	nextEdge := 100
	edge := func(kind string, source, dest, order int, extra string) int {
		nextEdge++
		fmt.Fprintf(&edges, `<dgm:cxn modelId="%s" type="%s" srcId="%s" destId="%s" srcOrd="%d" destOrd="0"%s/>`,
			id(nextEdge), kind, id(source), id(dest), order, extra)
		return nextEdge
	}
	presEdges := ` presId="` + smartArtProcessLayout + `"`
	shape := func(number, x, width int, geometry, label string) {
		transform := fmt.Sprintf(`<a:off x="%d" y="400"/><a:ext cx="%d" cy="200"/>`, x, width)
		text := ""
		if label != "" {
			text = `<dsp:txBody><a:p><a:r><a:t>` + label + `</a:t></a:r></a:p></dsp:txBody>`
		}
		fmt.Fprintf(&shapes, `<dsp:sp modelId="%s"><dsp:nvSpPr><dsp:cNvPr id="0" name=""/><dsp:cNvSpPr/></dsp:nvSpPr><dsp:spPr><a:xfrm>%s</a:xfrm><a:prstGeom prst="%s"/></dsp:spPr>%s<dsp:txXfrm>%s</dsp:txXfrm></dsp:sp>`,
			id(number), transform, geometry, text, transform)
	}
	point(1, ` type="doc"`, "")
	presentation(2, 1, 0, 0, "Name0", "root")
	edge("presOf", 1, 2, 0, presEdges)
	for i, label := range []string{"one", "two", "three"} {
		node, par, sib, display, arrow, connector := 10+i*10, 11+i*10, 12+i*10, 13+i*10, 14+i*10, 15+i*10
		ref := edge("parOf", 1, node, i, fmt.Sprintf(` parTransId="%s" sibTransId="%s"`, id(par), id(sib)))
		point(node, "", `<dgm:t><a:p><a:r><a:t>`+label+`</a:t></a:r></a:p></dgm:t>`)
		point(par, fmt.Sprintf(` type="parTrans" cxnId="%s"`, id(ref)), "")
		point(sib, fmt.Sprintf(` type="sibTrans" cxnId="%s"`, id(ref)), "")
		presentation(display, node, i, 3, "node", "node1")
		edge("presOf", node, display, 0, presEdges)
		edge("presParOf", 2, display, i*2, presEdges)
		shape(display, i*300+10, 200, "roundRect", label)
		if i == 2 {
			continue
		}
		presentation(arrow, sib, i, 2, "sibTrans", "sibTrans2D1")
		presentation(connector, sib, i, 2, "connectorText", "sibTrans2D1")
		edge("presOf", sib, arrow, 0, presEdges)
		edge("presOf", sib, connector, 1, presEdges)
		edge("presParOf", 2, arrow, i*2+1, presEdges)
		edge("presParOf", arrow, connector, 0, presEdges)
		shape(arrow, i*300+250, 30, "rightArrow", "")
	}
	parse := func(raw string) *node {
		n, err := parseXML([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	return &localSmartArt{
		layoutID: smartArtProcessLayout,
		data:     parse(smartArtDataStart + points.String() + "</dgm:ptLst><dgm:cxnLst>" + edges.String() + "</dgm:cxnLst></dgm:dataModel>"),
		drawing: parse(`<dsp:drawing xmlns:dsp="` + smartArtDrawingNS + `" xmlns:a="` + drawingNS + `"><dsp:spTree><dsp:nvGrpSpPr/><dsp:grpSpPr/>` +
			shapes.String() + `</dsp:spTree></dsp:drawing>`),
		frame: parse(`<wp:inline xmlns:wp="` + drawingWordNS + `"><wp:extent cx="900" cy="1000"/></wp:inline>`),
	}
}

func TestSmartArtNativeProcessReflowsBothGraphsAndDrawing(t *testing.T) {
	model := syntheticBasicProcess(t)
	process := model.process()
	if process == nil {
		t.Fatal("supported native process was rejected")
	}
	for _, tc := range []struct {
		action, label string
		want          []string
	}{
		{"append", "four", []string{"one", "two", "three", "four"}},
		{"delete_last", "", []string{"one", "two"}},
	} {
		data, draw, err := process.resize(&SmartArtStructureEdit{Action: tc.action, Label: tc.label})
		if err != nil {
			t.Fatal(err)
		}
		next := *model
		next.data, _ = parseXML(data)
		next.drawing, _ = parseXML(draw)
		edited := next.process()
		if edited == nil || len(edited.shapes) != len(tc.want)*2-1 ||
			!reflect.DeepEqual(previewSmartArt(data).Items, tc.want) {
			t.Fatalf("failed to validate changed graph and native geometry: %s", tc.action)
		}
		for i := range process.steps[:min(len(edited.steps), len(process.steps))] {
			if modelID(edited.steps[i].logical) != modelID(process.steps[i].logical) ||
				modelID(edited.steps[i].display) != modelID(process.steps[i].display) {
				t.Fatal("stable native identities changed")
			}
		}
	}
	for _, test := range []struct{ change, target string }{
		{`presStyleCnt="3"`, `presStyleCnt="9"`},
		{`type="presOf"`, `type="presParOf"`},
		{`parTransId="`, `obsolete="`},
	} {
		corrupt := *model
		corrupt.data, _ = parseXML([]byte(strings.Replace(string(model.data.source), test.change, test.target, 1)))
		if corrupt.process() != nil {
			t.Fatalf("ambiguous graph accepted: %s", test.change)
		}
	}
}

func TestSmartArtNativeProcessRefusesAmbiguousCollectionsAndOpaqueMetadata(t *testing.T) {
	model := syntheticBasicProcess(t)
	for _, tc := range []struct {
		name, part, match, replace string
	}{
		{"duplicate points", "data", "</dgm:ptLst>", "</dgm:ptLst><dgm:ptLst/>"},
		{"duplicate connections", "data", "</dgm:cxnLst>", "</dgm:cxnLst><dgm:cxnLst/>"},
		{"extra point metadata", "data", "<dgm:t>", "<dgm:prSet authoredID=\"keep\"/><dgm:t>"},
		{"extra connection attribute", "data", `type="parOf"`, `type="parOf" authoredID="keep"`},
		{"unknown cached text child", "drawing", "<a:r><a:t>", "<a:r><a:solidFill/><a:t>"},
		{"style reference outside tested template", "drawing", "<dsp:txBody>", `<dsp:style><a:lnRef idx="700"/></dsp:style><dsp:txBody>`},
		{"text beyond the box", "drawing", `<dsp:txXfrm><a:off x="10"`, `<dsp:txXfrm><a:off x="3"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := *model
			target := &bad.data
			if tc.part == "drawing" {
				target = &bad.drawing
			}
			if !strings.Contains(string((*target).source), tc.match) {
				t.Fatal("test fixture did not contain its target")
			}
			mutated, err := parseXML([]byte(strings.Replace(string((*target).source), tc.match, tc.replace, 1)))
			if err != nil {
				t.Fatal(err)
			}
			*target = mutated
			if bad.process() != nil {
				t.Fatal("unsafe structure became editable")
			}
		})
	}
}

func TestSmartArtNativeProcessDoesNotOfferUnfittableDelete(t *testing.T) {
	model := syntheticBasicProcess(t)
	raw := strings.Replace(string(model.drawing.source), `<dsp:txXfrm><a:off x="10"`, `<dsp:txXfrm><a:off x="9"`, 1)
	var err error
	model.drawing, err = parseXML([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	process := model.process()
	if process == nil || !process.canResize(4) || process.canResize(2) {
		t.Fatal("expected only the action whose prospective text bounds fit")
	}
}
