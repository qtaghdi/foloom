package docx

import (
	"bytes"
	"fmt"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
)

const (
	smartArtDrawingNS     = "http://schemas.microsoft.com/office/drawing/2008/diagram"
	smartArtDrawingRel    = "http://schemas.microsoft.com/office/2007/relationships/diagramDrawing"
	smartArtLayoutType    = "application/vnd.openxmlformats-officedocument.drawingml.diagramLayout+xml"
	smartArtStyleType     = "application/vnd.openxmlformats-officedocument.drawingml.diagramStyle+xml"
	smartArtColorsType    = "application/vnd.openxmlformats-officedocument.drawingml.diagramColors+xml"
	smartArtDrawingType   = "application/vnd.ms-office.drawingml.diagramDrawing+xml"
	smartArtProcessLayout = "urn:microsoft.com/office/officeart/2005/8/layout/process1"
)

type smartArtTextEdit struct {
	dataPart, drawingPart string
	semantic, cached      *node
}

func parseSmartArtEditPart(data []byte) (*node, error) {
	if len(data) == 0 || len(data) > maxSmartArtPartBytes {
		return nil, fmt.Errorf("DOCX SmartArt part is absent or exceeds the edit limit")
	}
	return parseXML(data)
}

func walkSmartArtNodes(n *node, visit func(*node)) {
	visit(n)
	for _, child := range n.children {
		walkSmartArtNodes(child, visit)
	}
}

func (p *documentPackage) smartArtPartByID(id, kind, mediaType string) string {
	if id == "" {
		return ""
	}
	rels, err := parseSmartArtEditPart(p.partData(documentRelationships, nil))
	if err != nil {
		return ""
	}
	filename := ""
	for _, rel := range rels.children {
		if attribute(rel, "", "Id") != id {
			continue
		}
		mode := attribute(rel, "", "TargetMode")
		if filename != "" || rel.name.Space != packageRelNS || rel.name.Local != "Relationship" ||
			attribute(rel, "", "Type") != kind || (mode != "" && mode != "Internal") {
			return ""
		}
		filename = resolveChartRelatedPart("word", attribute(rel, "", "Target"))
		if path.Dir(filename) != "word/diagrams" || path.Ext(filename) != ".xml" {
			return ""
		}
	}
	types, err := readPrintContentTypes(p.partData("[Content_Types].xml", nil))
	if err != nil || types.overrides[strings.ToLower(filename)] != strings.ToLower(mediaType) {
		return ""
	}
	return filename
}

func (p *documentPackage) exclusiveSmartArtParts(dataPart, drawingPart, drawingID string) bool {
	names, incoming := map[string]int{}, map[string]int{}
	cachedOwners := 0
	for _, item := range p.parts {
		name := item.header.Name
		if strings.HasSuffix(name, ".rels") {
			root, err := parseSmartArtEditPart(item.data)
			if err != nil {
				return false
			}
			base := path.Dir(path.Dir(name))
			for _, rel := range root.children {
				if attribute(rel, "", "TargetMode") == "External" {
					continue
				}
				target, err := url.PathUnescape(attribute(rel, "", "Target"))
				if err != nil {
					return false
				}
				resolved := strings.ToLower(resolveChartRelatedPart(base, target))
				incoming[resolved]++
			}
		}
		if path.Dir(name) == "word/diagrams" && bytes.Contains(item.data, []byte("dataModelExt")) {
			root, err := parseSmartArtEditPart(item.data)
			if err != nil {
				return false
			}
			walkSmartArtNodes(root, func(n *node) {
				if n.name.Space == smartArtDrawingNS && n.name.Local == "dataModelExt" && attribute(n, "", "relId") == drawingID {
					cachedOwners++
				}
			})
		}
		names[strings.ToLower(name)]++
	}
	dataKey, drawingKey := strings.ToLower(dataPart), strings.ToLower(drawingPart)
	return names[dataKey] == 1 && names[drawingKey] == 1 &&
		incoming[dataKey] == 1 && incoming[drawingKey] == 1 && cachedOwners == 1
}

func smartArtPlainLabel(body *node, raw []byte) *node {
	if body == nil {
		return nil
	}
	var paragraph, run, leaf *node
	for _, child := range body.children {
		switch child.name.Local {
		case "bodyPr", "lstStyle":
			if child.name.Space != drawingNS {
				return nil
			}
		case "p":
			if child.name.Space != drawingNS || paragraph != nil {
				return nil
			}
			paragraph = child
		default:
			return nil
		}
	}
	if paragraph == nil {
		return nil
	}
	for _, child := range paragraph.children {
		if child.name.Space != drawingNS {
			return nil
		}
		switch child.name.Local {
		case "pPr", "endParaRPr":
		case "r":
			if run != nil {
				return nil
			}
			run = child
		default:
			return nil
		}
	}
	if run == nil {
		return nil
	}
	for _, child := range run.children {
		if child.name.Space != drawingNS {
			return nil
		}
		switch child.name.Local {
		case "rPr":
		case "t":
			if leaf != nil || len(child.children) != 0 || !plainTextAttributes(child) ||
				len(child.text.String()) > maxSmartArtItemBytes || strings.Join(strings.Fields(child.text.String()), " ") != child.text.String() ||
				strings.Contains(string(raw[child.inner:child.endStart]), "<") {
				return nil
			}
			leaf = child
		default:
			return nil
		}
	}
	if leaf == nil || leaf.text.Len() == 0 {
		return nil
	}
	return leaf
}

type localSmartArt struct {
	dataPart, drawingPart string
	layoutID              string
	data, drawing, frame  *node
}

func (p *documentPackage) localBasicProcess(t target) *localSmartArt {
	if p.protection != "" || t.kind != "smartart_text" {
		return nil
	}
	body := t.paragraph.parent
	ranges, valid := contentControlRanges(body)
	if !valid || ranges[t.paragraph] {
		return nil
	}
	inline := singlePayload(t.run.child("drawing"))
	if inline == nil || inline.name.Space != drawingWordNS || inline.name.Local != "inline" {
		return nil
	}
	graph := childNS(childNS(inline, drawingNS, "graphic"), drawingNS, "graphicData")
	refs := childNS(graph, diagramNS, "relIds")
	dataID := diagramDataID(t.run)
	dataPart := p.smartArtPartByID(dataID, officeRelNS+"/diagramData", diagramDataContentType)
	layoutPart := p.smartArtPartByID(attribute(refs, officeRelNS, "lo"), officeRelNS+"/diagramLayout", smartArtLayoutType)
	layout, err := parseSmartArtEditPart(p.partData(layoutPart, nil))
	if dataPart == "" || err != nil || layout.name.Space != diagramNS || layout.name.Local != "layoutDef" {
		return nil
	}
	layoutID := attribute(layout, "", "uniqueId")
	if layoutID != smartArtProcessLayout && layoutID != foloomProcessLayout {
		return nil
	}
	use := 0
	walkSmartArtNodes(body.parent, func(n *node) {
		if n.name.Space == diagramNS && n.name.Local == "relIds" && attribute(n, officeRelNS, "dm") == dataID {
			use++
		}
	})
	if use != 1 {
		return nil
	}

	data, err := parseSmartArtEditPart(p.partData(dataPart, nil))
	if err != nil || data.name.Space != diagramNS || data.name.Local != "dataModel" {
		return nil
	}
	ext := childNS(childNS(data, diagramNS, "extLst"), drawingNS, "ext")
	// Office emits an unprefixed extension in the diagram namespace as well.
	if ext == nil {
		ext = childNS(childNS(data, diagramNS, "extLst"), diagramNS, "ext")
	}
	drawingID := attribute(childNS(ext, smartArtDrawingNS, "dataModelExt"), "", "relId")
	drawingPart := p.smartArtPartByID(drawingID, smartArtDrawingRel, smartArtDrawingType)
	if drawingPart == "" || !p.exclusiveSmartArtParts(dataPart, drawingPart, drawingID) {
		return nil
	}
	drawing, err := parseSmartArtEditPart(p.partData(drawingPart, nil))
	if err != nil || drawing.name.Space != smartArtDrawingNS || drawing.name.Local != "drawing" {
		return nil
	}

	return &localSmartArt{dataPart, drawingPart, layoutID, data, drawing, inline}
}

func (model *localSmartArt) textEdits() map[int]smartArtTextEdit {
	if model == nil {
		return nil
	}
	data, drawing := model.data, model.drawing

	points, connections := childNS(data, diagramNS, "ptLst"), childNS(data, diagramNS, "cxnLst")
	if points == nil {
		return nil
	}
	preview := smartArtHierarchy(points, connections)
	if preview == nil || preview.Truncated {
		return nil
	}
	for _, parent := range preview.Parents {
		if parent != -1 {
			return nil
		}
	}
	models := map[string]*node{}
	shapes := map[string][]*node{}
	for _, n := range points.children {
		models[attribute(n, "", "modelId")] = n
	}
	walkSmartArtNodes(drawing, func(n *node) {
		if n.name.Space == smartArtDrawingNS && n.name.Local == "sp" {
			id := attribute(n, "", "modelId")
			shapes[id] = append(shapes[id], n)
		}
	})
	var ordered []smartArtChild
	presentations := map[string][]string{}
	presentationOwners := map[string]int{}
	for _, conn := range connections.children {
		if conn.name.Space != diagramNS || conn.name.Local != "cxn" {
			continue
		}
		source, dest := attribute(conn, "", "srcId"), attribute(conn, "", "destId")
		switch attribute(conn, "", "type") {
		case "parOf", "":
			order, _ := strconv.ParseUint(attribute(conn, "", "srcOrd"), 10, 32)
			if attribute(models[source], "", "type") != "doc" {
				return nil
			}
			ordered = append(ordered, smartArtChild{id: dest, order: order})
		case "presOf":
			presentations[source] = append(presentations[source], dest)
			presentationOwners[dest]++
		}
	}
	if len(ordered) != len(preview.Items) {
		return nil
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].order < ordered[j].order })
	result := map[int]smartArtTextEdit{}
	for index, point := range ordered {
		pres := presentations[point.id]
		if len(pres) != 1 || len(shapes[pres[0]]) != 1 || presentationOwners[pres[0]] != 1 {
			continue
		}
		presPoint := models[pres[0]]
		if attribute(presPoint, "", "type") != "pres" || attribute(childNS(presPoint, diagramNS, "prSet"), "", "presAssocID") != point.id {
			continue
		}
		semantic := smartArtPlainLabel(childNS(models[point.id], diagramNS, "t"), data.source)
		cached := smartArtPlainLabel(childNS(shapes[pres[0]][0], smartArtDrawingNS, "txBody"), drawing.source)
		if semantic == nil || cached == nil || semantic.text.String() != preview.Items[index] || cached.text.String() != semantic.text.String() {
			continue
		}
		result[index+1] = smartArtTextEdit{model.dataPart, model.drawingPart, semantic, cached}
	}
	return result
}

func (p *documentPackage) updateSmartArtText(t target, op Operation, parts map[string][]byte) error {
	if op.SmartArtItem == nil || op.Text == "" || len(op.Text) > maxSmartArtItemBytes || !validText(op.Text) ||
		strings.Join(strings.Fields(op.Text), " ") != op.Text {
		return fmt.Errorf("DOCX SmartArt requires a plain nonempty label up to 256 bytes")
	}
	model := p.localBasicProcess(t)
	if model != nil && model.layoutID == foloomProcessLayout && !validProcessAppendLabel(op.Text) {
		return fmt.Errorf("DOCX Foloom Basic Process labels are limited to 48 UTF-8 bytes")
	}
	edit, ok := model.textEdits()[*op.SmartArtItem]
	if !ok || edit.semantic.text.String() != op.ExpectedText {
		return fmt.Errorf("protected or stale DOCX SmartArt label")
	}
	for _, target := range []struct {
		filename string
		leaf     *node
	}{{edit.dataPart, edit.semantic}, {edit.drawingPart, edit.cached}} {
		raw := p.partData(target.filename, nil)
		next := append(append([]byte(nil), raw[:target.leaf.inner]...), escapeText(op.Text)...)
		parts[target.filename] = append(next, raw[target.leaf.endStart:]...)
	}
	return nil
}
