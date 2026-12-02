package docx

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const writerTwipEMU = 635

type writerTextBoxFallback struct {
	rect                    *node
	declarations            []string
	widthIndex, heightIndex int
}

func writerTextBoxSize(t target, data []byte) *textBoxSizeTarget {
	if t.kind != "update_textbox_text" || t.paragraph.has("pPrChange") || t.node.has("rPrChange") ||
		bytes.Contains(data[t.node.start:t.node.end], []byte("<!--")) {
		return nil
	}
	// The ordinary text editor already validates the markup-compatibility
	// choice namespace, the paired plain text and the absence of linked boxes.
	stories := textBoxStories(t.node)
	if len(stories) != 2 {
		return nil
	}
	if texts, _ := plainTextBoxStories(stories, data); len(texts) != 2 {
		return nil
	}
	payload := uniqueChildNS(t.node, markupCompatNS, "AlternateContent")
	if payload == nil || len(payload.children) != 2 || !onlyNamespaceAttributes(payload) ||
		!onlyNamespaceAttributes(payload.children[1]) {
		return nil
	}
	choice := payload.children[0]
	if !drawingFields(choice, map[string]string{"Requires": attribute(choice, "", "Requires")}) {
		return nil
	}
	inline := singlePayload(singlePayload(choice))
	frame := fixedWriterTextBoxFrame(inline)
	if frame == nil {
		return nil
	}
	outer := uniqueChildNS(inline, drawingWordNS, "extent")
	size, ok := writerTextBoxDimensions(outer)
	if !ok || !size.valid() {
		return nil
	}
	transform := uniqueChildNS(uniqueChildNS(frame, shapeWordNS, "spPr"), drawingNS, "xfrm")
	inner := uniqueChildNS(transform, drawingNS, "ext")
	shapeSize, ok := writerTextBoxDimensions(inner)
	// Writer's shape coordinates use hundredths of a millimeter.
	if !ok || !closeTextBoxDimensions(size, shapeSize, 360) {
		return nil
	}
	rect := singlePayload(singlePayload(payload.children[1]))
	fallback := writerTextBoxFallbackSize(rect, size)
	if fallback == nil {
		return nil
	}
	return &textBoxSizeTarget{size: size, outer: outer, inner: inner, fallback: fallback}
}

func fixedWriterTextBoxFrame(inline *node) *node {
	if inline == nil || inline.name.Space != drawingWordNS || inline.name.Local != "inline" ||
		strings.TrimSpace(inline.text.String()) != "" ||
		(!onlyNamespaceAttributes(inline) && !drawingFields(inline, map[string]string{"distT": "0", "distB": "0", "distL": "0", "distR": "0"})) {
		return nil
	}
	children := inline.children
	if len(children) == 4 && children[1].name.Space == drawingWordNS && children[1].name.Local == "effectExtent" {
		effect := children[1]
		left := attribute(effect, "", "l")
		// Unfilled Writer boxes can include a symmetric horizontal effect
		// extent for fitted text. Its spacing stays unchanged when resizing.
		if previewNumber(left, 0, maxImageExtent) == nil ||
			!emptyDrawingProperties(effect, map[string]string{"l": left, "r": left, "t": "0", "b": "0"}) {
			return nil
		}
		children = []*node{children[0], children[2], children[3]}
	}
	if len(children) != 3 || !sameDrawingName(children[0], "extent") || !sameDrawingName(children[1], "docPr") ||
		len(children[1].children) != 0 || strings.TrimSpace(children[1].text.String()) != "" {
		return nil
	}
	graphic := children[2]
	if graphic.name.Space != drawingNS || graphic.name.Local != "graphic" {
		return nil
	}
	data := singlePayload(graphic)
	if data == nil || data.name.Space != drawingNS || data.name.Local != "graphicData" ||
		!drawingFields(data, map[string]string{"uri": shapeWordNS}) {
		return nil
	}
	shape := singlePayload(data)
	if shape == nil || shape.name.Space != shapeWordNS || shape.name.Local != "wsp" ||
		len(shape.children) != 5 || !onlyNamespaceAttributes(shape) {
		return nil
	}
	nonvisual := uniqueChildNS(shape, shapeWordNS, "cNvSpPr")
	if !emptyDrawingProperties(nonvisual, nil) {
		return nil
	}
	body := uniqueChildNS(shape, shapeWordNS, "bodyPr")
	fit := singlePayload(body)
	if fit == nil || fit.name.Space != drawingNS || fit.name.Local != "noAutofit" ||
		!drawingFields(body, map[string]string{"anchor": "t"}) || !emptyDrawingProperties(fit, nil) {
		return nil
	}
	geometry := uniqueChildNS(shape, shapeWordNS, "spPr")
	if geometry == nil || len(geometry.children) != 4 || !onlyNamespaceAttributes(geometry) {
		return nil
	}
	transform := uniqueChildNS(geometry, drawingNS, "xfrm")
	if transform == nil || len(transform.children) != 2 || !onlyNamespaceAttributes(transform) ||
		!emptyDrawingProperties(uniqueChildNS(transform, drawingNS, "off"), map[string]string{"x": "0", "y": "0"}) {
		return nil
	}
	preset := uniqueChildNS(geometry, drawingNS, "prstGeom")
	adjustments := singlePayload(preset)
	if adjustments == nil || adjustments.name.Space != drawingNS || adjustments.name.Local != "avLst" ||
		!drawingFields(preset, map[string]string{"prst": "rect"}) || !emptyDrawingProperties(adjustments, nil) {
		return nil
	}
	line := uniqueChildNS(geometry, drawingNS, "ln")
	linePaint := singlePayload(line)
	if linePaint == nil || linePaint.name.Space != drawingNS || linePaint.name.Local != "noFill" ||
		!drawingFields(line, map[string]string{"w": "0"}) || !emptyDrawingProperties(linePaint, nil) ||
		!emptyDrawingProperties(uniqueChildNS(geometry, drawingNS, "noFill"), nil) {
		return nil
	}
	style := uniqueChildNS(shape, shapeWordNS, "style")
	if style == nil || len(style.children) != 4 || !onlyNamespaceAttributes(style) {
		return nil
	}
	for _, name := range []string{"lnRef", "fillRef", "effectRef", "fontRef"} {
		index := "0"
		if name == "fontRef" {
			index = "minor"
		}
		if !emptyDrawingProperties(uniqueChildNS(style, drawingNS, name), map[string]string{"idx": index}) {
			return nil
		}
	}
	return shape
}

func writerTextBoxDimensions(n *node) (TextBoxSizeEdit, bool) {
	if n == nil {
		return TextBoxSizeEdit{}, false
	}
	cx, cy := attribute(n, "", "cx"), attribute(n, "", "cy")
	if !emptyDrawingProperties(n, map[string]string{"cx": cx, "cy": cy}) {
		return TextBoxSizeEdit{}, false
	}
	width := previewNumber(cx, 12700-writerTwipEMU, maxImageExtent+writerTwipEMU)
	height := previewNumber(cy, 12700-writerTwipEMU, maxImageExtent+writerTwipEMU)
	if width == nil || height == nil {
		return TextBoxSizeEdit{}, false
	}
	return TextBoxSizeEdit{WidthEMU: *width, HeightEMU: *height}, true
}

func closeTextBoxDimensions(a, b TextBoxSizeEdit, tolerance int) bool {
	dx, dy := a.WidthEMU-b.WidthEMU, a.HeightEMU-b.HeightEMU
	return dx >= -tolerance && dx <= tolerance && dy >= -tolerance && dy <= tolerance
}

func writerTextBoxFallbackSize(rect *node, size TextBoxSizeEdit) *writerTextBoxFallback {
	if rect == nil || rect.name.Space != visualMarkupNS || rect.name.Local != "rect" ||
		len(rect.children) != 3 || strings.TrimSpace(rect.text.String()) != "" ||
		attribute(rect, "", "id") == "" || attribute(rect, "", "stroked") != "f" || attribute(rect, officeVMLNS, "allowincell") != "t" {
		return nil
	}
	keys := map[string]string{"id": "", "stroked": "", "allowincell": officeVMLNS, "style": ""}
	for _, attr := range rect.attrs {
		if isNamespaceAttribute(attr) {
			continue
		}
		space, known := keys[attr.Name.Local]
		if !known || attr.Name.Space != space {
			return nil
		}
		delete(keys, attr.Name.Local)
	}
	box := uniqueChildNS(rect, visualMarkupNS, "textbox")
	if box == nil || !onlyNamespaceAttributes(box) ||
		!fixedWriterVMLStroke(uniqueChildNS(rect, visualMarkupNS, "stroke")) ||
		!fixedWriterVMLFill(uniqueChildNS(rect, visualMarkupNS, "fill")) {
		return nil
	}
	raw := strings.Split(attribute(rect, "", "style"), ";")
	indexes := map[string]int{}
	values := map[string]int{}
	for i, line := range raw {
		key, value, valid := strings.Cut(line, ":")
		if line == "" && i == len(raw)-1 {
			continue
		}
		if _, duplicate := indexes[key]; duplicate || !valid {
			return nil
		}
		indexes[key] = i
		switch key {
		case "width", "height":
			points, hasUnit := strings.CutSuffix(value, "pt")
			if !hasUnit || len(points) > 9 || strings.Count(points, ".") > 1 ||
				strings.Trim(points, "0123456789.") != "" {
				return nil
			}
			v, err := strconv.ParseFloat(points, 64)
			if err != nil || v <= 0 || v > 1441 {
				return nil
			}
			values[key] = int(math.Round(v * 12700))
		case "mso-wrap-style":
			if value != "square" {
				return nil
			}
		case "v-text-anchor":
			if value != "top" {
				return nil
			}
		default:
			return nil
		}
	}
	fallbackSize := TextBoxSizeEdit{WidthEMU: values["width"], HeightEMU: values["height"]}
	if !closeTextBoxDimensions(size, fallbackSize, writerTwipEMU) {
		return nil
	}
	return &writerTextBoxFallback{rect: rect, declarations: raw, widthIndex: indexes["width"], heightIndex: indexes["height"]}
}

func fixedWriterVMLFill(fill *node) bool {
	if fill == nil || len(fill.children) != 0 || strings.TrimSpace(fill.text.String()) != "" {
		return false
	}
	seen := map[string]bool{}
	for _, attr := range fill.attrs {
		if isNamespaceAttribute(attr) {
			continue
		}
		if seen[attr.Name.Local] || !(attr.Name.Local == "on" && attr.Name.Space == "" && attr.Value == "false" ||
			attr.Name.Local == "detectmouseclick" && attr.Name.Space == officeVMLNS && attr.Value == "t") {
			return false
		}
		seen[attr.Name.Local] = true
	}
	return seen["on"]
}

func fixedWriterVMLStroke(stroke *node) bool {
	if stroke == nil {
		return false
	}
	color := attribute(stroke, "", "color")
	return strings.HasPrefix(color, "#") && validRectangleColor(strings.TrimPrefix(color, "#")) &&
		emptyDrawingProperties(stroke, map[string]string{"color": color, "joinstyle": "round", "endcap": "flat"})
}

func resizeWriterTextBox(data []byte, info *textBoxSizeTarget, size TextBoxSizeEdit) ([]replacement, error) {
	fallback := info.fallback
	style := fallback.declarations
	style[fallback.widthIndex] = "width:" + strconv.FormatFloat(float64(size.WidthEMU)/12700, 'f', 4, 64) + "pt"
	style[fallback.heightIndex] = "height:" + strconv.FormatFloat(float64(size.HeightEMU)/12700, 'f', 4, 64) + "pt"
	dimensions := map[string]string{"cx": strconv.Itoa(size.WidthEMU), "cy": strconv.Itoa(size.HeightEMU)}
	var edits []replacement
	for _, change := range []struct {
		node       *node
		attributes map[string]string
	}{
		{info.outer, dimensions}, {info.inner, dimensions}, {fallback.rect, map[string]string{"style": strings.Join(style, ";")}},
	} {
		n := change.node
		opening := string(data[n.start:n.inner])
		updated, err := patchOpeningAttributes(opening, "", change.attributes, nil)
		if err != nil {
			return nil, fmt.Errorf("update DOCX Writer text-box dimensions: %w", err)
		}
		if strings.HasSuffix(opening, "/>") {
			updated = strings.TrimSuffix(updated, ">") + "/>"
		}
		edits = append(edits, replacement{start: n.start, end: n.inner, data: []byte(updated)})
	}
	return edits, nil
}
