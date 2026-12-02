package docx

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type ShapeAnchorOffset struct {
	HorizontalEMU *int `json:"horizontalEmu" jsonschema:"Horizontal position from the column start in EMUs"`
	VerticalEMU   *int `json:"verticalEmu" jsonschema:"Vertical position from the paragraph start in EMUs"`
}

type ShapeAnchorPreview struct {
	HorizontalFrom string             `json:"horizontalFrom,omitempty"`
	VerticalFrom   string             `json:"verticalFrom,omitempty"`
	Horizontal     string             `json:"horizontal,omitempty"`
	Vertical       string             `json:"vertical,omitempty"`
	Wrap           string             `json:"wrap,omitempty"`
	Offset         *ShapeAnchorOffset `json:"offset,omitempty"`
	Limit          *ShapeAnchorOffset `json:"limit,omitempty"`
}

type ImportedShapePreview struct {
	Kind      string              `json:"kind"`
	Name      string              `json:"name,omitempty"`
	WidthEMU  int                 `json:"widthEmu,omitempty"`
	HeightEMU int                 `json:"heightEmu,omitempty"`
	Stroke    string              `json:"stroke,omitempty"`
	Fallback  bool                `json:"fallback,omitempty"`
	Anchor    *ShapeAnchorPreview `json:"anchor,omitempty"`
}

func standaloneShapeFrame(n *node) (frame, shape *node, fallback bool) {
	payload := n
	if n.is("r") {
		payload = shapeRunPayload(n)
	}
	if payload == nil {
		return nil, nil, false
	}
	if payload.name.Space == markupCompatNS && payload.name.Local == "AlternateContent" {
		choice := uniqueChildNS(payload, markupCompatNS, "Choice")
		fallback = uniqueChildNS(payload, markupCompatNS, "Fallback") != nil
		if choice == nil || !fallback || len(payload.children) != 2 {
			return nil, nil, false
		}
		requires := strings.Fields(attribute(choice, "", "Requires"))
		if len(requires) != 1 || namespaceForPrefix(choice, requires[0]) != shapeWordNS {
			return nil, nil, false
		}
		payload = singlePayload(choice)
		if payload != nil && payload.is("r") {
			payload = shapeRunPayload(payload)
		}
	}
	if payload == nil || !payload.is("drawing") {
		return nil, nil, false
	}
	frame = singlePayload(payload)
	if frame == nil || !sameDrawingName(frame, "inline") && !sameDrawingName(frame, "anchor") {
		return nil, nil, false
	}
	data := uniqueChildNS(uniqueChildNS(frame, drawingNS, "graphic"), drawingNS, "graphicData")
	shape = singlePayload(data)
	if attribute(data, "", "uri") != shapeWordNS || shape == nil || shape.name.Space != shapeWordNS || shape.name.Local != "wsp" {
		return nil, nil, false
	}
	return frame, shape, fallback
}

func shapeRunPayload(run *node) *node {
	children := run.children
	if len(children) > 0 && children[0].is("rPr") {
		children = children[1:]
	}
	if len(children) != 1 || strings.TrimSpace(run.text.String()) != "" {
		return nil
	}
	return children[0]
}

func drawingWrap(frame *node) string {
	var kind string
	for _, child := range frame.children {
		if child.name.Space != drawingWordNS {
			continue
		}
		switch child.name.Local {
		case "wrapNone", "wrapSquare", "wrapTight", "wrapThrough", "wrapTopAndBottom":
			if kind != "" {
				return ""
			}
			kind = child.name.Local
		}
	}
	return kind
}

func anchorAxis(frame *node, axis string) (origin, value string) {
	position := uniqueChildNS(frame, drawingWordNS, axis)
	origin = reviewText(attribute(position, "", "relativeFrom"), 40)
	child := singlePayload(position)
	if child != nil && child.name.Space == drawingWordNS && (child.name.Local == "align" || child.name.Local == "posOffset") {
		value = reviewText(child.text.String(), 40)
	}
	return origin, value
}

func importedShapeObject(n *node) *ObjectInfo {
	frame, shape, fallback := standaloneShapeFrame(n)
	if frame == nil || frame.name.Local == "inline" && !fallback {
		return nil
	}
	props := uniqueChildNS(shape, shapeWordNS, "spPr")
	geom := uniqueChildNS(props, drawingNS, "prstGeom")
	out := &ImportedShapePreview{
		Kind: "shape", Fallback: fallback,
		Name: reviewText(attribute(uniqueChildNS(frame, drawingWordNS, "docPr"), "", "name"), 160),
	}
	size := uniqueChildNS(frame, drawingWordNS, "extent")
	if width := previewNumber(attribute(size, "", "cx"), 1, maxImageExtent); width != nil {
		out.WidthEMU = *width
	}
	if height := previewNumber(attribute(size, "", "cy"), 1, maxImageExtent); height != nil {
		out.HeightEMU = *height
	}
	result := &ObjectInfo{Kind: "shape", ImportedShape: out}
	switch attribute(geom, "", "prst") {
	case "line":
		out.Kind = "line"
		line := uniqueChildNS(props, drawingNS, "ln")
		transform := uniqueChildNS(props, drawingNS, "xfrm")
		adjustments := singlePayload(geom)
		if transform != nil && onlyNamespaceAttributes(transform) && adjustmentListEmpty(adjustments) &&
			simpleImportedLineStroke(line) {
			if stroke := solidShapeColor(uniqueChildNS(line, drawingNS, "solidFill")); stroke != nil {
				out.Stroke = attribute(stroke, "", "val")
			}
		}
	case "rect":
		out.Kind = "rectangle"
	}
	if box := uniqueChildNS(uniqueChildNS(shape, shapeWordNS, "txbx"), wordNS, "txbxContent"); box != nil {
		out.Kind, result.Kind = "textbox", "textbox"
		result.Text = reviewText(textContent(box), 1024)
	}
	if frame.name.Local == "anchor" {
		anchor := &ShapeAnchorPreview{Wrap: drawingWrap(frame)}
		anchor.HorizontalFrom, anchor.Horizontal = anchorAxis(frame, "positionH")
		anchor.VerticalFrom, anchor.Vertical = anchorAxis(frame, "positionV")
		out.Anchor = anchor
	}
	return result
}

func adjustmentListEmpty(adjustments *node) bool {
	return adjustments != nil && adjustments.name.Space == drawingNS && adjustments.name.Local == "avLst" &&
		onlyNamespaceAttributes(adjustments) && len(adjustments.children) == 0 && strings.TrimSpace(adjustments.text.String()) == ""
}

func simpleImportedLineStroke(line *node) bool {
	if line == nil || !drawingFields(line, map[string]string{"w": "12700"}) {
		return false
	}
	for _, child := range line.children {
		if child.name.Space != drawingNS || child.name.Local != "solidFill" && child.name.Local != "round" {
			return false
		}
	}
	return true
}

func shapePositionNodes(t target, data []byte) (*node, *node, int, int) {
	frame, shape, fallback := standaloneShapeFrame(t.run)
	if frame == nil || !sameDrawingName(frame, "anchor") || fallback ||
		!dedicatedDrawingParagraph(t, data) || !plainVisualParagraphProperties(t.paragraph) ||
		attribute(frame, "", "simplePos") != "0" || attribute(frame, "", "locked") != "0" ||
		attribute(frame, "", "behindDoc") != "0" || drawingWrap(frame) != "wrapTopAndBottom" {
		return nil, nil, 0, 0
	}
	// Position edits are limited to basic frames whose wrap and other layout properties stay fixed.
	wrap := uniqueChildNS(frame, drawingWordNS, "wrapTopAndBottom")
	if !onlyNamespaceAttributes(wrap) || len(wrap.children) != 0 || strings.TrimSpace(wrap.text.String()) != "" ||
		bytes.Contains(data[frame.start:frame.end], []byte("<!--")) || len(shape.children) != 3 || !simpleShapeAnchorFrame(frame) {
		return nil, nil, 0, 0
	}
	graphic := uniqueChildNS(uniqueChildNS(frame, drawingNS, "graphic"), drawingNS, "graphicData")
	if inspectBasicLine(frame, graphic) == nil && inspectBasicRectangle(frame, graphic) == nil {
		return nil, nil, 0, 0
	}
	x, xv := drawingAnchorOffsetNode(frame, data, "positionH", "column", 50000*635)
	y, yv := drawingAnchorOffsetNode(frame, data, "positionV", "paragraph", maxPictureVerticalOffset)
	return x, y, xv, yv
}

func drawingAnchorOffsetNode(frame *node, data []byte, axis, relative string, maximum int) (*node, int) {
	position := uniqueChildNS(frame, drawingWordNS, axis)
	if position == nil || !drawingFields(position, map[string]string{"relativeFrom": relative}) {
		return nil, 0
	}
	offset := singlePayload(position)
	if offset == nil || !sameDrawingName(offset, "posOffset") || len(offset.children) != 0 || !onlyNamespaceAttributes(offset) {
		return nil, 0
	}
	number := previewNumber(offset.text.String(), 0, maximum)
	if number == nil || !bytes.Equal(data[offset.inner:offset.endStart], []byte(strconv.Itoa(*number))) {
		return nil, 0
	}
	return offset, *number
}

func simpleShapeAnchorFrame(frame *node) bool {
	names := []string{"simplePos", "positionH", "positionV", "extent", "effectExtent", "wrapTopAndBottom", "docPr", "cNvGraphicFramePr"}
	var last = -1
	for index, child := range frame.children {
		if index == len(frame.children)-1 {
			return child.name.Space == drawingNS && child.name.Local == "graphic"
		}
		i := slices.Index(names, child.name.Local)
		if child.name.Space != drawingWordNS || i <= last {
			return false
		}
		last = i
		switch child.name.Local {
		case "simplePos":
			if !drawingFields(child, map[string]string{"x": "0", "y": "0"}) || len(child.children) != 0 {
				return false
			}
		case "effectExtent":
			if !drawingFields(child, map[string]string{"l": "0", "t": "0", "r": "0", "b": "0"}) || len(child.children) != 0 {
				return false
			}
		case "docPr", "cNvGraphicFramePr":
			if len(child.children) != 0 {
				return false
			}
		}
	}
	return false
}

func shapeAnchorOffsets(t target, data []byte, settings *node, settingsErr error) (*ShapeAnchorOffset, *ShapeAnchorOffset, *node, *node) {
	if !allowControlEditsInSettings(settings, settingsErr) {
		return nil, nil, nil, nil
	}
	x, y, xv, yv := shapePositionNodes(t, data)
	if x == nil || y == nil {
		return nil, nil, nil, nil
	}
	page, ok := pictureColumnPage(t.paragraph.parent)
	if !ok {
		return nil, nil, nil, nil
	}
	frame := x.parent.parent
	extent := uniqueChildNS(frame, drawingWordNS, "extent")
	width := previewNumber(attribute(extent, "", "cx"), 1, maxImageExtent)
	height := previewNumber(attribute(extent, "", "cy"), 1, maxImageExtent)
	if width == nil || height == nil {
		return nil, nil, nil, nil
	}
	xLimit := (page.Width-page.Left-page.Right)*635 - *width
	yLimit := min((page.Height-page.Top-page.Bottom)*635-*height, maxPictureVerticalOffset)
	if xLimit < xv || yLimit < yv {
		return nil, nil, nil, nil
	}
	return &ShapeAnchorOffset{&xv, &yv}, &ShapeAnchorOffset{&xLimit, &yLimit}, x, y
}

func projectShapeAnchorOffsets(blocks []Block, targets map[string]target, data []byte, settings *node, settingsErr error) {
	for _, block := range blocks {
		if block.Paragraph == nil {
			continue
		}
		for _, run := range block.Paragraph.Runs {
			if t := targets[run.ID]; t.kind == "shape_anchor" {
				anchor := run.Object.ImportedShape.Anchor
				anchor.Offset, anchor.Limit, _, _ = shapeAnchorOffsets(t, data, settings, settingsErr)
			}
		}
	}
}

func (p *documentPackage) updateShapeAnchor(t target, offset *ShapeAnchorOffset) ([]replacement, error) {
	_, _, settings, settingsErr := p.pageSettings(nil)
	current, limit, x, y := shapeAnchorOffsets(t, p.document, settings, settingsErr)
	if current == nil || offset == nil || offset.HorizontalEMU == nil || offset.VerticalEMU == nil {
		return nil, fmt.Errorf("invalid or protected DOCX shape anchor")
	}
	var updates []replacement
	for _, axis := range []struct {
		node                  *node
		value, current, limit int
	}{{x, *offset.HorizontalEMU, *current.HorizontalEMU, *limit.HorizontalEMU}, {y, *offset.VerticalEMU, *current.VerticalEMU, *limit.VerticalEMU}} {
		if axis.value < 0 || axis.value > axis.limit {
			return nil, fmt.Errorf("DOCX shape anchor exceeds supported position")
		}
		if axis.value != axis.current {
			updates = append(updates, replacement{axis.node.inner, axis.node.endStart, []byte(strconv.Itoa(axis.value))})
		}
	}
	if len(updates) == 0 {
		return nil, fmt.Errorf("unchanged DOCX shape anchor")
	}
	return updates, nil
}
