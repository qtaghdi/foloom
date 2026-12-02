package docx

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// Editing coordinates can retain a native Writer-style anchor even when its
// metadata makes conversion to our inline/floating presets unsafe.
func importedPictureOffset(frame *node, data []byte) (*node, int) {
	if frame == nil || !emptyDrawingProperties(uniqueChildNS(frame, drawingWordNS, "wrapTopAndBottom"), nil) {
		return nil, 0
	}
	return drawingAnchorOffsetNode(frame, data, "positionH", "column", 50000*635)
}

func importedPictureSquareAlignment(frame *node, data []byte) (*node, string) {
	if frame == nil || attribute(frame, "", "distT") != "0" {
		return nil, ""
	}
	h := uniqueChildNS(frame, drawingWordNS, "positionH")
	align := singlePayload(h)
	if align == nil || !sameDrawingName(align, "align") || !drawingFields(h, map[string]string{"relativeFrom": "column"}) ||
		len(align.children) != 0 || !onlyNamespaceAttributes(align) {
		return nil, ""
	}
	side := align.text.String()
	wrapSide := squareWrapTextSide(side)
	if wrapSide == "" || !bytes.Equal(data[align.inner:align.endStart], []byte(side)) ||
		!emptyDrawingProperties(uniqueChildNS(frame, drawingWordNS, "wrapSquare"), map[string]string{"wrapText": wrapSide}) {
		return nil, ""
	}
	return align, "square_" + side
}

func importedPictureFrame(t target, data []byte, layout ParagraphLayout) *node {
	if !dedicatedDrawingParagraph(t, data) || !plainImportedPictureParagraph(t.paragraph) ||
		layout.Bidi || layout.TextDirection != "" || layout.Left != nil || layout.Right != nil ||
		layout.FirstLine != nil || layout.Hanging != nil || t.paragraph.child("pPr").child("ind") != nil {
		return nil
	}
	frame := t.run.child("drawing").children[0]
	if !sameDrawingName(frame, "anchor") || strings.TrimSpace(frame.text.String()) != "" ||
		!plainImportedPictureFrame(frame) || !plainImportedPictureGraphic(frame) {
		return nil
	}
	vertical, y := drawingAnchorOffsetNode(frame, data, "positionV", "paragraph", maxPictureVerticalOffset)
	reserved := previewNumber(attribute(frame, "", "distT"), 0, maxPictureVerticalOffset)
	// Writer rounds the reserved top distance by at most one twip.
	if vertical == nil || reserved == nil || y < *reserved || y-*reserved > 635 {
		return nil
	}
	return frame
}

func plainImportedPictureParagraph(p *node) bool {
	if plainVisualParagraphProperties(p) {
		return true
	}
	props := p.child("pPr")
	if countChild(p, "pPr") != 1 || strings.TrimSpace(props.text.String()) != "" {
		return false
	}
	seen := map[string]bool{}
	for _, child := range props.children {
		name := child.name.Local
		if child.name.Space != wordNS || seen[name] || len(child.children) != 0 || strings.TrimSpace(child.text.String()) != "" {
			return false
		}
		seen[name] = true
		switch name {
		case "pStyle":
			if child.attr("val") != "Normal" {
				return false
			}
		case "autoSpaceDE", "bidi":
			if v := child.attr("val"); v != "0" && v != "false" && v != "off" {
				return false
			}
		case "rPr":
			if !onlyNamespaceAttributes(child) {
				return false
			}
		case "jc", "spacing", "widowControl", "keepLines":
		default:
			return false
		}
	}
	return true
}

func plainImportedPictureFrame(frame *node) bool {
	height := attribute(frame, "", "relativeHeight")
	_, err := strconv.ParseUint(height, 10, 32)
	topDistance := attribute(frame, "", "distT")
	inCell := attribute(frame, "", "layoutInCell")
	if err != nil || previewNumber(topDistance, 0, maxPictureVerticalOffset) == nil || inCell != "0" && inCell != "1" {
		return false
	}
	fields := map[string]string{
		"distT": topDistance, "distB": "0", "distL": "0", "distR": "0", "simplePos": "0",
		"relativeHeight": height, "behindDoc": "0", "locked": "0", "layoutInCell": inCell, "allowOverlap": "0",
	}
	if !drawingFields(frame, fields) || len(frame.children) < 7 {
		return false
	}
	children := frame.children
	for i, name := range []string{"simplePos", "positionH", "positionV", "extent"} {
		if !sameDrawingName(children[i], name) {
			return false
		}
	}
	if !emptyDrawingProperties(children[0], map[string]string{"x": "0", "y": "0"}) {
		return false
	}
	tail := children[4:]
	if sameDrawingName(tail[0], "effectExtent") {
		if !emptyDrawingProperties(tail[0], map[string]string{"l": "0", "t": "0", "r": "0", "b": "0"}) {
			return false
		}
		tail = tail[1:]
	}
	if (len(tail) != 3 && len(tail) != 4) ||
		(!sameDrawingName(tail[0], "wrapTopAndBottom") && !sameDrawingName(tail[0], "wrapSquare")) ||
		!sameDrawingName(tail[1], "docPr") ||
		len(tail) == 4 && !sameDrawingName(tail[2], "cNvGraphicFramePr") {
		return false
	}
	last := tail[len(tail)-1]
	return last.name.Space == drawingNS && last.name.Local == "graphic"
}

func (p *documentPackage) flipImportedSquarePicture(t target, placement string) (replacement, error) {
	side := strings.TrimPrefix(placement, "square_")
	wrapSide := squareWrapTextSide(side)
	if !strings.HasPrefix(placement, "square_") || wrapSide == "" || placement == t.picturePlacement {
		return replacement{}, fmt.Errorf("unsupported DOCX imported square picture placement or unchanged layout")
	}
	align := t.importedPictureAlign
	frame := align.parent.parent
	_, relationship := pictureFrameInfo(frame)
	if _, _, err := imageConfig(p.partData(p.picturePartMap()[relationship], nil), maxImageReadBytes); err != nil {
		return replacement{}, err
	}
	wrap := uniqueChildNS(frame, drawingWordNS, "wrapSquare")
	original := string(p.document[wrap.start:wrap.inner])
	opening, err := patchOpeningAttributes(original, "", map[string]string{"wrapText": wrapSide}, nil)
	if err != nil {
		return replacement{}, err
	}
	if strings.HasSuffix(original, "/>") {
		opening = strings.TrimSuffix(opening, ">") + "/>"
	}
	var updated strings.Builder
	updated.WriteString(side)
	updated.Write(p.document[align.endStart:wrap.start])
	updated.WriteString(opening)
	return replacement{align.inner, wrap.inner, []byte(updated.String())}, nil
}

func emptyDrawingProperties(n *node, fields map[string]string) bool {
	return n != nil && len(n.children) == 0 && strings.TrimSpace(n.text.String()) == "" && drawingFields(n, fields)
}

func plainImportedPictureGraphic(frame *node) bool {
	data := singlePayload(uniqueChildNS(frame, drawingNS, "graphic"))
	if data == nil || data.name.Space != drawingNS || data.name.Local != "graphicData" || attribute(data, "", "uri") != pictureNS {
		return false
	}
	picture := singlePayload(data)
	if picture == nil || picture.name.Space != pictureNS || picture.name.Local != "pic" {
		return false
	}
	fill := uniqueChildNS(picture, pictureNS, "blipFill")
	blip := uniqueChildNS(fill, drawingNS, "blip")
	stretch := singlePayload(uniqueChildNS(fill, drawingNS, "stretch"))
	if blip == nil || len(blip.children) != 0 || len(fill.children) != 2 ||
		stretch == nil || stretch.name.Space != drawingNS || stretch.name.Local != "fillRect" || !emptyDrawingProperties(stretch, nil) {
		return false
	}
	shape := uniqueChildNS(picture, pictureNS, "spPr")
	geometry := uniqueChildNS(shape, drawingNS, "prstGeom")
	transform := uniqueChildNS(shape, drawingNS, "xfrm")
	if transform == nil || !onlyNamespaceAttributes(transform) || len(transform.children) != 2 ||
		attribute(geometry, "", "prst") != "rect" || !adjustmentListEmpty(singlePayload(geometry)) {
		return false
	}
	if len(shape.children) != 2 {
		if len(shape.children) != 3 || !emptyDrawingProperties(uniqueChildNS(shape, drawingNS, "noFill"), nil) {
			return false
		}
	}
	extent := uniqueChildNS(frame, drawingWordNS, "extent")
	offset := uniqueChildNS(transform, drawingNS, "off")
	size := uniqueChildNS(transform, drawingNS, "ext")
	info, relationship := pictureFrameInfo(frame)
	return info != nil && relationship != "" && emptyDrawingProperties(offset, map[string]string{"x": "0", "y": "0"}) &&
		emptyDrawingProperties(size, map[string]string{"cx": attribute(extent, "", "cx"), "cy": attribute(extent, "", "cy")})
}

func (p *documentPackage) moveImportedPicture(t target, placement string, horizontal, vertical *int) (replacement, error) {
	xNode := t.importedPictureOffset
	if placement != "floating_offset" || horizontal == nil || t.pictureOffsetLimit == nil ||
		*horizontal < 0 || *horizontal > *t.pictureOffsetLimit {
		return replacement{}, fmt.Errorf("invalid DOCX imported picture horizontal offset")
	}
	frame := xNode.parent.parent
	yNode, currentY := drawingAnchorOffsetNode(frame, p.document, "positionV", "paragraph", maxPictureVerticalOffset)
	if vertical != nil && (yNode == nil || t.pictureVerticalOffsetLimit == nil ||
		*vertical < 0 || *vertical > *t.pictureVerticalOffsetLimit) {
		return replacement{}, fmt.Errorf("invalid DOCX imported picture vertical offset")
	}
	currentX, err := strconv.Atoi(xNode.text.String())
	if err != nil {
		return replacement{}, fmt.Errorf("invalid DOCX imported picture horizontal coordinate")
	}
	moveX, moveY := *horizontal != currentX, vertical != nil && *vertical != currentY
	if !moveX && !moveY {
		return replacement{}, fmt.Errorf("DOCX imported picture offset is unchanged")
	}
	_, relationship := pictureFrameInfo(frame)
	if _, _, err := imageConfig(p.partData(p.picturePartMap()[relationship], nil), maxImageReadBytes); err != nil {
		return replacement{}, err
	}
	if !moveY {
		return replacement{xNode.inner, xNode.endStart, []byte(strconv.Itoa(*horizontal))}, nil
	}

	// Keep the native frame and the small rounding difference used by Writer
	// between the vertical coordinate and the reserved distance above it.
	oldDistance := previewNumber(attribute(frame, "", "distT"), 0, maxPictureVerticalOffset)
	if oldDistance == nil || currentY < *oldDistance || currentY-*oldDistance > 635 {
		return replacement{}, fmt.Errorf("unsupported DOCX imported picture top distance")
	}
	distance := max(0, *vertical-(currentY-*oldDistance))
	opening, err := patchOpeningAttributes(string(p.document[frame.start:frame.inner]), "", map[string]string{"distT": strconv.Itoa(distance)}, nil)
	if err != nil {
		return replacement{}, err
	}
	var updated strings.Builder
	updated.WriteString(opening)
	updated.Write(p.document[frame.inner:xNode.inner])
	if moveX {
		updated.WriteString(strconv.Itoa(*horizontal))
	} else {
		updated.Write(p.document[xNode.inner:xNode.endStart])
	}
	updated.Write(p.document[xNode.endStart:yNode.inner])
	updated.WriteString(strconv.Itoa(*vertical))
	return replacement{frame.start, yNode.endStart, []byte(updated.String())}, nil
}

// The importer already checked this dedicated, effect-free frame and its
// placement. Discard only the floating coordinates and wrap element. Extent,
// effectExtent, drawing identity and graphic are also valid inline children.
func (p *documentPackage) restoreImportedPictureInline(t target) (replacement, error) {
	frame := childNS(t.run.child("drawing"), drawingWordNS, "anchor")
	wrap := uniqueChildNS(frame, drawingWordNS, "wrapTopAndBottom")
	if wrap == nil {
		wrap = uniqueChildNS(frame, drawingWordNS, "wrapSquare")
	}
	extent := uniqueChildNS(frame, drawingWordNS, "extent")
	if wrap == nil || extent == nil || extent.end > wrap.start {
		return replacement{}, fmt.Errorf("invalid DOCX imported picture frame")
	}
	_, relation := pictureFrameInfo(frame)
	if _, _, err := imageConfig(p.partData(p.picturePartMap()[relation], nil), maxImageReadBytes); err != nil {
		return replacement{}, err
	}
	var raw strings.Builder
	prefix, err := writePictureFrameOpening(&raw, frame, p.document, inlinePlacement)
	if err != nil {
		return replacement{}, err
	}
	raw.WriteString(">")
	raw.Write(p.document[extent.start:wrap.start])
	raw.Write(p.document[wrap.end:frame.endStart])
	raw.WriteString("</" + prefix + inlinePlacement + ">")
	return replacement{frame.start, frame.end, []byte(raw.String())}, nil
}
