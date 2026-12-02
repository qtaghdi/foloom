package docx

import (
	"fmt"
	"strconv"
	"strings"
)

// TextBoxSizeEdit changes the two coupled extents of a regular inline WPS box.
type TextBoxSizeEdit struct {
	WidthEMU  int `json:"widthEmu" jsonschema:"Inline text-box width in EMUs, from 12700 through 18288000"`
	HeightEMU int `json:"heightEmu" jsonschema:"Inline text-box height in EMUs, from 12700 through 18288000"`
}

func (size TextBoxSizeEdit) valid() bool {
	return LineSizeEdit(size).valid()
}

type textBoxSizeTarget struct {
	size                  TextBoxSizeEdit
	outer, inner, autoFit *node
	fallback              *writerTextBoxFallback
}

func inlineTextBoxSizeNodes(t target, data []byte) *textBoxSizeTarget {
	if t.kind != "update_textbox_text" || t.node.has("rPrChange") || t.paragraph.has("pPrChange") {
		return nil
	}
	// This path owns regular DrawingML. Writer's paired fallback has its own
	// geometry validation and keeps both representations in sync.
	drawing := t.node.child("drawing")
	inline := singlePayload(drawing)
	if inline == nil || inline.name.Space != drawingWordNS || inline.name.Local != "inline" {
		return nil
	}
	for _, child := range inline.children {
		if child.name.Space == drawingWordNS {
			switch child.name.Local {
			case "extent", "effectExtent", "docPr":
			case "cNvGraphicFramePr":
				if len(child.children) > 0 {
					return nil // Includes graphic frame locks.
				}
			default:
				return nil
			}
		} else if child.name.Space != drawingNS || child.name.Local != "graphic" {
			return nil // Includes relative extensions.
		}
	}
	graphic := uniqueChildNS(uniqueChildNS(inline, drawingNS, "graphic"), drawingNS, "graphicData")
	shape := singlePayload(graphic)
	if shape == nil || shape.name.Space != shapeWordNS || shape.name.Local != "wsp" || len(shape.children) != 4 {
		return nil
	}
	nonvisual := uniqueChildNS(shape, shapeWordNS, "cNvSpPr")
	props := uniqueChildNS(shape, shapeWordNS, "spPr")
	if nonvisual == nil || len(nonvisual.children) != 0 || attribute(nonvisual, "", "txBox") != "1" ||
		props == nil || !onlyNamespaceAttributes(props) ||
		uniqueChildNS(shape, shapeWordNS, "txbx") == nil {
		return nil
	}
	body := uniqueChildNS(shape, shapeWordNS, "bodyPr")
	if body == nil || len(body.children) > 1 || strings.TrimSpace(body.text.String()) != "" {
		return nil
	}
	var autoFit *node
	if len(body.children) == 1 {
		fit := body.children[0]
		if fit.name.Space != drawingNS || len(fit.children) != 0 || !onlyNamespaceAttributes(fit) ||
			strings.TrimSpace(string(data[fit.inner:fit.endStart])) != "" {
			return nil
		}
		switch fit.name.Local {
		case "spAutoFit":
			autoFit = fit
		case "noAutofit":
		default: // Do not replace text scaling or other body features.
			return nil
		}
	}
	transform := uniqueChildNS(props, drawingNS, "xfrm")
	geometry := uniqueChildNS(props, drawingNS, "prstGeom")
	if transform == nil || len(transform.children) != 2 || !onlyNamespaceAttributes(transform) ||
		attribute(geometry, "", "prst") != "rect" {
		return nil
	}
	for _, child := range props.children {
		if child.name.Space != drawingNS || child.name.Local == "extLst" {
			return nil
		}
	}
	offset := uniqueChildNS(transform, drawingNS, "off")
	if attribute(offset, "", "x") != "0" || attribute(offset, "", "y") != "0" {
		return nil
	}
	outer := uniqueChildNS(inline, drawingWordNS, "extent")
	inner := uniqueChildNS(transform, drawingNS, "ext")
	if !canResizeShape(data, outer, inner) {
		return nil
	}
	width := previewNumber(attribute(outer, "", "cx"), 12700, maxImageExtent)
	height := previewNumber(attribute(outer, "", "cy"), 12700, maxImageExtent)
	if width == nil || height == nil || attribute(inner, "", "cx") != strconv.Itoa(*width) || attribute(inner, "", "cy") != strconv.Itoa(*height) {
		return nil
	}
	return &textBoxSizeTarget{size: TextBoxSizeEdit{WidthEMU: *width, HeightEMU: *height}, outer: outer, inner: inner, autoFit: autoFit}
}

func projectTextBoxEdits(blocks []Block, targets map[string]target, data []byte, settings *node, settingsErr error) {
	if !allowControlEditsInSettings(settings, settingsErr) {
		return
	}
	var ranges map[*node]bool
	var inspected, valid bool
	for _, block := range blocks {
		if block.Paragraph == nil {
			continue
		}
		for i := range block.Paragraph.Runs {
			run := &block.Paragraph.Runs[i]
			t := targets[run.ID]
			if t.kind != "update_textbox_text" || run.Object == nil {
				continue
			}
			if !inspected {
				ranges, valid = contentControlRanges(t.paragraph.parent)
				inspected = true
			}
			if valid && !ranges[t.paragraph] {
				if info := inspectTextBoxSize(t, data); info != nil {
					run.Object.TextBoxSize = &info.size
					run.Object.DeleteEditable = info.fallback == nil && canRemoveTextBoxRun(t.node, data)
				}
			}
		}
	}
}

func inspectTextBoxSize(t target, data []byte) *textBoxSizeTarget {
	if info := inlineTextBoxSizeNodes(t, data); info != nil {
		return info
	}
	return writerTextBoxSize(t, data)
}

func resizeTextBox(t target, data []byte, edit TextBoxSizeEdit) ([]replacement, error) {
	info := inspectTextBoxSize(t, data)
	if info == nil || !edit.valid() || edit == info.size {
		return nil, fmt.Errorf("invalid or unsupported DOCX text-box size")
	}
	ranges, valid := contentControlRanges(t.paragraph.parent)
	if !valid || ranges[t.paragraph] {
		return nil, fmt.Errorf("protected DOCX text-box size")
	}
	if info.fallback != nil {
		return resizeWriterTextBox(data, info, edit)
	}
	edits, err := resizeShape(data, info.outer, info.inner, edit.WidthEMU, edit.HeightEMU)
	if err != nil {
		return nil, err
	}
	if fit := info.autoFit; fit != nil {
		// Explicit frame dimensions must remain fixed. With spAutoFit Writer
		// is allowed to shrink the selected height to the text on reload.
		edits = append(edits, replacement{start: fit.start, end: fit.end,
			data: []byte(`<dwtf:noAutofit xmlns:dwtf="` + drawingNS + `"/>`)})
	}
	return edits, nil
}
