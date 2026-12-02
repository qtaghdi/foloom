package docx

import (
	"bytes"
	"strings"
)

func markDisplayMathMoves(root *node, paragraphs map[*node]*Paragraph, protected map[*node]bool, targets map[string]target, styles previewStyles) {
	body := root.child("body")
	if !bytes.Contains(root.source, []byte("oMathPara")) {
		return
	}
	ranged, valid := contentControlRanges(body)
	if !valid {
		return
	}
	safe := func(p *node, ordinary bool) bool {
		view := paragraphs[p]
		return view != nil && !protected[p] && !ranged[p] && !view.PageBreakBefore && !view.PageBreakAfter &&
			!view.ColumnBreakAfter && view.OutlineLevel == nil && view.List == nil && !p.has("lastRenderedPageBreak") &&
			movableVisualParagraph(p, root.source, styles, ordinary, view)
	}
	for i, p := range body.children {
		if childNS(p, mathNS, "oMathPara") == nil || !safe(p, false) {
			continue
		}
		equation := dedicatedDisplayEquation(p)
		if equation == nil {
			continue
		}
		for _, run := range paragraphs[p].Runs {
			t := targets[run.ID]
			if t.kind != "math_object" || t.node != equation {
				continue
			}
			if i > 0 {
				before := body.children[i-1]
				if safe(before, true) && whitespaceBetween(root.source, before, p) {
					t.moveUp = before
				}
			}
			if i+1 < len(body.children) {
				after := body.children[i+1]
				if safe(after, true) && whitespaceBetween(root.source, p, after) {
					t.moveDown = after
				}
			}
			targets[run.ID] = t
		}
	}
}

func dedicatedDisplayEquation(p *node) *node {
	var equation *node
	for _, child := range p.children {
		switch {
		case child.is("pPr"):
		case child.is("r") && equation == nil && displayEquationBlankRun(child):
		case child.name.Space == mathNS && child.name.Local == "oMathPara" && equation == nil:
			equation = displayMathPayload(child)
			if equation == child {
				return nil
			}
		default:
			return nil
		}
	}
	return equation
}

// Writer may put an empty formatting run before its display equation.
func displayEquationBlankRun(run *node) bool {
	if !onlyNamespaceAttributes(run) || strings.TrimSpace(run.text.String()) != "" {
		return false
	}
	for _, child := range run.children {
		if len(child.children) != 0 || child.text.Len() != 0 {
			return false
		}
		switch {
		case child.is("rPr") && onlyNamespaceAttributes(child):
		case child.is("t") && plainTextAttributes(child):
		default:
			return false
		}
	}
	return countChild(run, "rPr") <= 1 && countChild(run, "t") <= 1
}

func allowDisplayMathMoves(settings *node, err error) bool {
	if !allowControlEditsInSettings(settings, err) || countChild(settings, "trackRevisions") > 1 {
		return false
	}
	track := settings.child("trackRevisions")
	if track == nil {
		return true
	}
	switch track.attr("val") {
	case "0", "off", "false":
		return len(track.children) == 0 && strings.TrimSpace(track.text.String()) == ""
	}
	return false
}

func projectDisplayMathMoves(blocks []Block, targets map[string]target, settings *node, settingsErr error) {
	if !allowDisplayMathMoves(settings, settingsErr) {
		return
	}
	for _, block := range blocks {
		if block.Paragraph == nil {
			continue
		}
		for _, run := range block.Paragraph.Runs {
			t := targets[run.ID]
			if run.Object != nil && t.kind == "math_object" {
				run.Object.MoveDisplayMathUp = t.moveUp != nil
				run.Object.MoveDisplayMathDown = t.moveDown != nil
			}
		}
	}
}
