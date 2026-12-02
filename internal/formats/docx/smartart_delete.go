package docx

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const wordDrawing2010NS = "http://schemas.microsoft.com/office/word/2010/wordprocessingDrawing"

func smartArtPlacementFields(n *node, fields ...string) bool {
	if n == nil || strings.TrimSpace(n.text.String()) != "" {
		return false
	}
	for _, field := range n.attrs {
		if !isNamespaceAttribute(field) && (field.Name.Space != "" || !slices.Contains(fields, field.Name.Local)) {
			return false
		}
	}
	return true
}

func smartArtPlacementLeaf(n *node, fields ...string) bool {
	return smartArtPlacementFields(n, fields...) && len(n.children) == 0
}

// Whole-placement deletion is deliberately separate from label and step edits.
// Deleting the run preserves all parts and relationships for other consumers.
func (p *documentPackage) deletableSmartArtPlacement(t target, process *basicProcess) bool {
	if process == nil || bytes.Contains(p.document[t.run.start:t.run.end], []byte("<!--")) ||
		!smartArtPlacementFields(t.run) {
		return false
	}
	drawing := t.run.child("drawing")
	if !smartArtPlacementFields(drawing) || singlePayload(drawing) != process.frame {
		return false
	}
	if props := t.run.child("rPr"); props != nil {
		if t.run.children[0] != props || !smartArtPlacementFields(props) || len(props.children) > 1 ||
			len(props.children) == 1 && (!props.children[0].is("noProof") || !smartArtPlacementLeaf(props.children[0])) {
			return false
		}
	}
	frame := process.frame
	if strings.TrimSpace(frame.text.String()) != "" {
		return false
	}
	for _, attr := range frame.attrs {
		switch {
		case isNamespaceAttribute(attr):
		case attr.Name.Space == "" && slices.Contains([]string{"distT", "distB", "distL", "distR"}, attr.Name.Local) && attr.Value == "0":
		case attr.Name.Space == wordDrawing2010NS && (attr.Name.Local == "anchorId" || attr.Name.Local == "editId"):
			if _, err := strconv.ParseUint(attr.Value, 16, 32); err != nil || len(attr.Value) != 8 {
				return false
			}
		default:
			return false
		}
	}
	extent := uniqueChildNS(frame, drawingWordNS, "extent")
	effect := uniqueChildNS(frame, drawingWordNS, "effectExtent")
	props := uniqueChildNS(frame, drawingWordNS, "docPr")
	frameProperties := uniqueChildNS(frame, drawingWordNS, "cNvGraphicFramePr")
	graphic := uniqueChildNS(frame, drawingNS, "graphic")
	want := []*node{extent}
	if effect != nil {
		if !smartArtPlacementLeaf(effect, "l", "t", "r", "b") {
			return false
		}
		want = append(want, effect)
	}
	want = append(want, props, frameProperties, graphic)
	if !slices.Equal(frame.children, want) || !smartArtPlacementLeaf(extent, "cx", "cy") ||
		!smartArtPlacementLeaf(props, "id", "name", "descr", "title") || !smartArtPlacementLeaf(frameProperties) ||
		!smartArtPlacementFields(graphic) {
		return false
	}
	id, err := strconv.ParseUint(attribute(props, "", "id"), 10, 32)
	if err != nil || id == 0 || attribute(props, "", "name") == "" {
		return false
	}
	graph := singlePayload(graphic)
	refs := singlePayload(graph)
	if !smartArtPlacementFields(graph, "uri") || refs == nil || len(refs.children) != 0 || strings.TrimSpace(refs.text.String()) != "" {
		return false
	}
	for _, field := range refs.attrs {
		if !isNamespaceAttribute(field) && (field.Name.Space != officeRelNS ||
			!slices.Contains([]string{"dm", "lo", "qs", "cs"}, field.Name.Local)) {
			return false
		}
	}
	for _, companion := range []struct{ attr, kind, media, element string }{
		{"qs", "diagramQuickStyle", smartArtStyleType, "styleDef"},
		{"cs", "diagramColors", smartArtColorsType, "colorsDef"},
	} {
		part := p.smartArtPartByID(attribute(refs, officeRelNS, companion.attr), officeRelNS+"/"+companion.kind, companion.media)
		root, err := parseSmartArtEditPart(p.partData(part, nil))
		if err != nil || root.name.Space != diagramNS || root.name.Local != companion.element {
			return false
		}
	}
	return true
}

func (p *documentPackage) deleteSmartArtPlacement(t target) (replacement, error) {
	if !p.deletableSmartArtPlacement(t, p.localBasicProcess(t).process()) {
		return replacement{}, fmt.Errorf("protected or unsupported DOCX SmartArt placement")
	}
	return replacement{start: t.run.start, end: t.run.end}, nil
}
