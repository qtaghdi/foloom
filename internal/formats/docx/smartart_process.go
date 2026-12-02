package docx

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

const minProcessSteps = 2
const maxProcessSteps = 12
const maxProcessStepBytes = 48

type SmartArtStructureEdit struct {
	Action              string `json:"action" jsonschema:"append, delete_last, or move_step"`
	ExpectedLast        string `json:"expectedLast" jsonschema:"Exact label of the last current Basic Process step"`
	Label               string `json:"label,omitempty" jsonschema:"New label for append only"`
	Step                int    `json:"step,omitempty" jsonschema:"One-based step to move"`
	Destination         int    `json:"destination,omitempty" jsonschema:"One-based adjacent destination for move_step"`
	ExpectedStep        string `json:"expectedStep,omitempty" jsonschema:"Exact current label of step for move_step"`
	ExpectedDestination string `json:"expectedDestination,omitempty" jsonschema:"Exact current label of destination for move_step"`
}

type basicProcess struct {
	*localSmartArt
	points, connections, group *node
	doc, presentationRoot      string
	steps                      []processStep
	shapes                     []processShape
	frameWidth, frameHeight    int
}

type processStep struct {
	logical, parent, sibling, display, arrow, arrowText *node
	baseLink, displayLink                               *node
	label                                               smartArtTextEdit
}

type processEdge struct {
	kind, source, destination string
	position                  int
}

func modelID(n *node) string { return attribute(n, "", "modelId") }

func (model *localSmartArt) process() *basicProcess {
	return model.processWithLabels(nil)
}

func (model *localSmartArt) processWithLabels(labels map[int]smartArtTextEdit) *basicProcess {
	if model == nil {
		return nil
	}
	points, connections := uniqueChildNS(model.data, diagramNS, "ptLst"), uniqueChildNS(model.data, diagramNS, "cxnLst")
	if points == nil || connections == nil || !onlyNamespaceAttributes(points) || !onlyNamespaceAttributes(connections) || bytes.Contains(model.data.source, []byte("<!--")) ||
		bytes.Contains(model.drawing.source, []byte("<!--")) {
		return nil
	}
	if len(points.children) > 6*maxProcessSteps || len(connections.children) > 7*maxProcessSteps-3 {
		return nil
	}
	if labels == nil {
		labels = model.textEdits()
	}
	count := len(labels)
	if count < minProcessSteps || count > maxProcessSteps ||
		len(points.children) != 6*count || len(connections.children) != 7*count-3 {
		return nil
	}
	p := &basicProcess{localSmartArt: model, points: points, connections: connections, steps: make([]processStep, count)}
	pointMap, used := map[string]*node{}, map[string]bool{}
	for _, n := range points.children {
		id := modelID(n)
		if n.name.Space != diagramNS || n.name.Local != "pt" || !bindingUUID.MatchString(id) || used[strings.ToUpper(id)] {
			return nil
		}
		if attribute(n, "", "type") != "doc" && !supportedProcessXML(n, p.layoutID == foloomProcessLayout) {
			return nil
		}
		used[strings.ToUpper(id)], pointMap[id] = true, n
	}
	actual := map[processEdge]*node{}
	for _, n := range connections.children {
		id, kind := modelID(n), attribute(n, "", "type")
		src, dst := attribute(n, "", "srcId"), attribute(n, "", "destId")
		order, err := strconv.Atoi(attribute(n, "", "srcOrd"))
		if n.name.Space != diagramNS || n.name.Local != "cxn" || !bindingUUID.MatchString(id) || used[strings.ToUpper(id)] ||
			pointMap[src] == nil || pointMap[dst] == nil || err != nil || order < 0 || order > 2*maxProcessSteps ||
			attribute(n, "", "destOrd") != "0" || !supportedProcessXML(n, p.layoutID == foloomProcessLayout) {
			return nil
		}
		used[strings.ToUpper(id)] = true
		if kind == "" {
			kind = "parOf"
		}
		if kind == "parOf" {
			if attribute(n, "", "presId") != "" {
				return nil
			}
			if attribute(pointMap[src], "", "type") != "doc" || (p.doc != "" && p.doc != src) || order >= count ||
				p.steps[order].logical != nil {
				return nil
			}
			p.doc = src
			parent, sibling := pointMap[attribute(n, "", "parTransId")], pointMap[attribute(n, "", "sibTransId")]
			if attribute(parent, "", "type") != "parTrans" || attribute(sibling, "", "type") != "sibTrans" ||
				attribute(parent, "", "cxnId") != id || attribute(sibling, "", "cxnId") != id ||
				strings.TrimSpace(diagramPointText(sibling)) != "" {
				return nil
			}
			logicalType := attribute(pointMap[dst], "", "type")
			if logicalType != "" && logicalType != "node" {
				return nil
			}
			p.steps[order] = processStep{logical: pointMap[dst], parent: parent, sibling: sibling, baseLink: n, label: labels[order+1]}
		} else if attribute(n, "", "presId") != p.layoutID || attribute(n, "", "parTransId") != "" || attribute(n, "", "sibTransId") != "" {
			return nil
		}
		edge := processEdge{kind, src, dst, order}
		if actual[edge] != nil {
			return nil
		}
		actual[edge] = n
	}
	if p.doc == "" {
		return nil
	}
	presentations := map[string]map[string]*node{}
	for _, n := range points.children {
		if attribute(n, "", "type") != "pres" {
			continue
		}
		props := uniqueChildNS(n, diagramNS, "prSet")
		owner, role := attribute(props, "", "presAssocID"), attribute(props, "", "presName")
		if owner == "" || role == "" {
			return nil
		}
		if presentations[owner] == nil {
			presentations[owner] = map[string]*node{}
		}
		if presentations[owner][role] != nil {
			return nil
		}
		presentations[owner][role] = n
	}
	p.presentationRoot = modelID(presentations[p.doc]["Name0"])
	need := func(kind, src, dst string, ord int) bool {
		return actual[processEdge{kind, src, dst, ord}] != nil
	}
	if p.presentationRoot == "" || !need("presOf", p.doc, p.presentationRoot, 0) {
		return nil
	}
	for i := range p.steps {
		step := &p.steps[i]
		if step.logical == nil || step.label.semantic == nil || step.label.cached == nil ||
			len(step.label.semantic.text.String()) > maxProcessStepBytes {
			return nil
		}
		item, sib := modelID(step.logical), modelID(step.sibling)
		step.display = presentations[item]["node"]
		did := modelID(step.display)
		step.displayLink = actual[processEdge{"presParOf", p.presentationRoot, did, 2 * i}]
		if !processRole(step.display, "node1", i, count) || !need("presOf", item, did, 0) || step.displayLink == nil {
			return nil
		}
		if i == count-1 {
			if len(presentations[sib]) > 0 || childNS(step.sibling, diagramNS, "t") != nil {
				return nil
			}
			continue
		}
		step.arrow, step.arrowText = presentations[sib]["sibTrans"], presentations[sib]["connectorText"]
		a, c := modelID(step.arrow), modelID(step.arrowText)
		if !processRole(step.arrow, "sibTrans2D1", i, count-1) || !processRole(step.arrowText, "sibTrans2D1", i, count-1) ||
			!need("presOf", sib, a, 0) || !need("presOf", sib, c, 1) || !need("presParOf", p.presentationRoot, a, 2*i+1) ||
			!need("presParOf", a, c, 0) {
			return nil
		}
	}
	if !p.matchProcessDrawing() {
		return nil
	}
	return p
}

func processRole(n *node, label string, index, count int) bool {
	props := uniqueChildNS(n, diagramNS, "prSet")
	return props != nil && attribute(props, "", "presStyleLbl") == label &&
		attribute(props, "", "presStyleIdx") == strconv.Itoa(index) &&
		attribute(props, "", "presStyleCnt") == strconv.Itoa(count)
}

func diagramPointText(n *node) string {
	if n == nil {
		return ""
	}
	var value strings.Builder
	walkSmartArtNodes(n, func(x *node) {
		if x.name.Space == drawingNS && x.name.Local == "t" {
			value.WriteString(x.text.String())
		}
	})
	return value.String()
}

type processTransform struct {
	offset, extent      *node
	x, y, width, height int
}

type processShape struct {
	shape          *node
	geometry, text processTransform
}

func processPosition(n *node) (processTransform, bool) {
	if n == nil || !onlyNamespaceAttributes(n) || len(n.children) != 2 {
		return processTransform{}, false
	}
	off, ext := uniqueChildNS(n, drawingNS, "off"), uniqueChildNS(n, drawingNS, "ext")
	if off == nil || ext == nil || len(off.children) != 0 || len(ext.children) != 0 ||
		!drawingFields(off, map[string]string{"x": attribute(off, "", "x"), "y": attribute(off, "", "y")}) ||
		!drawingFields(ext, map[string]string{"cx": attribute(ext, "", "cx"), "cy": attribute(ext, "", "cy")}) {
		return processTransform{}, false
	}
	x := previewNumber(attribute(off, "", "x"), 0, maxImageExtent)
	y := previewNumber(attribute(off, "", "y"), 0, maxImageExtent)
	w := previewNumber(attribute(ext, "", "cx"), 1, maxImageExtent)
	h := previewNumber(attribute(ext, "", "cy"), 1, maxImageExtent)
	if x == nil || y == nil || w == nil || h == nil {
		return processTransform{}, false
	}
	return processTransform{off, ext, *x, *y, *w, *h}, true
}

func (p *basicProcess) matchProcessDrawing() bool {
	group := uniqueChildNS(p.drawing, smartArtDrawingNS, "spTree")
	frameSize := uniqueChildNS(p.frame, drawingWordNS, "extent")
	w := previewNumber(attribute(frameSize, "", "cx"), 1, maxImageExtent)
	h := previewNumber(attribute(frameSize, "", "cy"), 1, maxImageExtent)
	if group == nil || len(p.drawing.children) != 1 || w == nil || h == nil || len(group.children) != 2*len(p.steps)+1 {
		return false
	}
	if childNS(group, smartArtDrawingNS, "nvGrpSpPr") != group.children[0] ||
		childNS(group, smartArtDrawingNS, "grpSpPr") != group.children[1] || len(group.children[1].children) != 0 {
		return false
	}
	p.group, p.frameWidth, p.frameHeight = group, *w, *h
	for i, n := range group.children[2:] {
		step := p.steps[i/2]
		id, form := modelID(step.display), "roundRect"
		if i%2 == 1 {
			id, form = modelID(step.arrow), "rightArrow"
		}
		props := uniqueChildNS(n, smartArtDrawingNS, "spPr")
		shape := uniqueChildNS(props, drawingNS, "prstGeom")
		properties := childNS(childNS(n, smartArtDrawingNS, "nvSpPr"), smartArtDrawingNS, "cNvPr")
		if n.name.Space != smartArtDrawingNS || n.name.Local != "sp" || modelID(n) != id || !supportedProcessXML(n, p.layoutID == foloomProcessLayout) ||
			attribute(shape, "", "prst") != form ||
			!emptyDrawingProperties(properties, map[string]string{"id": "0", "name": ""}) {
			return false
		}
		outer, ok1 := processPosition(uniqueChildNS(props, drawingNS, "xfrm"))
		inner, ok2 := processPosition(uniqueChildNS(n, smartArtDrawingNS, "txXfrm"))
		if !ok1 || !ok2 || !p.processBoxFits(outer, inner) {
			return false
		}
		if i%2 == 1 && diagramPointText(n) != "" {
			return false
		}
		p.shapes = append(p.shapes, processShape{n, outer, inner})
	}
	return regularProcessDrawing(p.shapes)
}

func regularProcessDrawing(shapes []processShape) bool {
	advance := (shapes[len(shapes)-1].geometry.x - shapes[0].geometry.x) / (len(shapes) / 2)
	if advance <= shapes[0].geometry.width {
		return false
	}
	for i, shape := range shapes {
		first := shapes[i%2]
		for j, own := range []processTransform{shape.geometry, shape.text} {
			ref := []processTransform{first.geometry, first.text}[j]
			offset := own.x - ref.x - (i/2)*advance
			if offset < -maxProcessSteps || offset > maxProcessSteps || own.y != ref.y || own.width != ref.width || own.height != ref.height {
				return false
			}
		}
	}
	return true
}

func validProcessAppendLabel(label string) bool {
	return label != "" && len(label) <= maxProcessStepBytes && validText(label) &&
		strings.Join(strings.Fields(label), " ") == label
}

func (p *documentPackage) updateSmartArtStructure(t target, edit *SmartArtStructureEdit, parts map[string][]byte) error {
	process := p.localBasicProcess(t).process()
	if edit == nil || process == nil || edit.ExpectedLast != process.steps[len(process.steps)-1].label.semantic.text.String() {
		return fmt.Errorf("protected or stale DOCX Basic Process structure")
	}
	if edit.Action == "move_step" {
		if edit.Step < 1 || edit.Step > len(process.steps) || edit.Destination < 1 || edit.Destination > len(process.steps) ||
			(edit.Destination != edit.Step+1 && edit.Destination != edit.Step-1) || edit.Label != "" ||
			edit.ExpectedStep != process.steps[edit.Step-1].label.semantic.text.String() ||
			edit.ExpectedDestination != process.steps[edit.Destination-1].label.semantic.text.String() {
			return fmt.Errorf("DOCX Basic Process needs adjacent steps and their current labels")
		}
		data, drawing, err := process.reorder(edit.Step-1, edit.Destination-1)
		if err != nil {
			return err
		}
		parts[process.dataPart], parts[process.drawingPart] = data, drawing
		return nil
	}
	if edit.Step != 0 || edit.Destination != 0 || edit.ExpectedStep != "" || edit.ExpectedDestination != "" {
		return fmt.Errorf("unexpected DOCX Basic Process movement fields")
	}
	switch edit.Action {
	case "append":
		if !process.canResize(len(process.steps)+1) || !validProcessAppendLabel(edit.Label) {
			return fmt.Errorf("DOCX Basic Process appends a plain label of up to 48 bytes")
		}
	case "delete_last":
		if !process.canResize(len(process.steps)-1) || edit.Label != "" {
			return fmt.Errorf("DOCX Basic Process requires at least two steps")
		}
	default:
		return fmt.Errorf("invalid DOCX Basic Process structure action")
	}
	data, drawing, err := process.resize(edit)
	if err != nil {
		return err
	}
	parts[process.dataPart], parts[process.drawingPart] = data, drawing
	return nil
}
