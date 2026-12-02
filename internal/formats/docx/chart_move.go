package docx

import (
	"fmt"
	"strings"
)

func markDrawingMoves(root *node, paragraphs map[*node]*Paragraph, protected map[*node]bool, targets map[string]target, styles previewStyles) {
	body := root.child("body")
	if !body.has("drawing") {
		return
	}
	shapeAllowed := !body.has("permStart") && !body.has("permEnd")
	ranged, valid := bodyRangeBlocks(body)
	if !valid {
		return
	}
	safe := func(p *node) bool {
		view := paragraphs[p]
		return view != nil && !protected[p] && !ranged[p] && !view.PageBreakBefore && !view.PageBreakAfter &&
			view.List == nil && view.OutlineLevel == nil
	}
	isCaptionNeighbor := func(i int) bool {
		return i >= 0 && i < len(body.children) && drawingCaptionNeighbor(body.children[i], styles)
	}
	for i, p := range body.children {
		if !safe(p) || !p.has("drawing") {
			continue
		}
		var before, after *node
		if i > 0 {
			before = body.children[i-1]
		}
		if i+1 < len(body.children) {
			after = body.children[i+1]
		}
		// A caption can belong to the drawing on either side of its paragraph.
		if isCaptionNeighbor(i-1) || isCaptionNeighbor(i+1) {
			continue
		}
		for _, run := range paragraphs[p].Runs {
			t := targets[run.ID]
			smartArt := t.kind == "smartart_text"
			if (t.kind != "chart" && (!shapeAllowed || !smartArt && !inlineShapeTarget(t))) || !dedicatedDrawingParagraph(t, root.source) {
				continue
			}
			validParagraph := func(p *node, isNeighbor bool) bool {
				if !safe(p) {
					return false
				}
				if smartArt {
					return !paragraphs[p].ColumnBreakAfter && movableVisualParagraph(p, root.source, styles, isNeighbor, paragraphs[p])
				}
				return plainVisualParagraphProperties(p) && (!isNeighbor || paragraphs[p].StructureEditable)
			}
			if !validParagraph(p, false) {
				continue
			}
			if t.kind == "chart" && !deletableInlineChart(t, root.source) {
				continue
			}
			if t.kind == "update_textbox_text" && !plainInlineTextBox(t, root.source) {
				continue
			}
			if validParagraph(before, true) && !isCaptionNeighbor(i-2) && whitespaceBetween(root.source, before, p) {
				t.moveUp = before
			}
			if validParagraph(after, true) && !isCaptionNeighbor(i+2) && whitespaceBetween(root.source, p, after) {
				t.moveDown = after
			}
			targets[run.ID] = t
		}
	}
}

func drawingCaptionNeighbor(p *node, styles previewStyles) bool {
	if !p.is("p") {
		return false
	}
	style := p.child("pPr").child("pStyle").attr("val")
	if strings.EqualFold(style, "Caption") || p.has("fldSimple") || p.has("fldChar") || p.has("instrText") {
		return true
	}
	for _, ancestor := range styles.chain(style, "paragraph") {
		if strings.EqualFold(ancestor.attr("styleId"), "Caption") || strings.EqualFold(ancestor.child("name").attr("val"), "Caption") {
			return true
		}
	}
	return false
}

func (p *documentPackage) moveInlineChart(t target, operation string) (replacement, error) {
	if t.kind != "chart" || t.moveUp == nil && t.moveDown == nil {
		return replacement{}, fmt.Errorf("protected or unsupported DOCX chart movement")
	}
	if title, _, _ := p.chartTitle(chartRelationshipID(t.run)); title == nil {
		return replacement{}, fmt.Errorf("unsupported or externally linked DOCX chart")
	}
	return movePreservedParagraph(p.document, t, operation)
}

func inlineShapeTarget(t target) bool {
	return t.kind == "inline_line" || t.kind == "inline_rectangle" || t.kind == "update_textbox_text"
}

func projectShapeMoves(blocks []Block, targets map[string]target, settings *node, settingsErr error) {
	if !allowControlEditsInSettings(settings, settingsErr) {
		return
	}
	for _, block := range blocks {
		if block.Paragraph == nil {
			continue
		}
		for i := range block.Paragraph.Runs {
			run := &block.Paragraph.Runs[i]
			t := targets[run.ID]
			if run.Object != nil && inlineShapeTarget(t) {
				run.Object.MoveShapeUp = t.moveUp != nil
				run.Object.MoveShapeDown = t.moveDown != nil
			}
		}
	}
}
