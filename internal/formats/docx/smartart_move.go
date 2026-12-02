package docx

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

func smartArtMoveParagraph(p *node, data []byte, styles previewStyles, isText bool, view *Paragraph) bool {
	if bytes.Contains(data[p.start:p.end], []byte("<!--")) || strings.TrimSpace(p.text.String()) != "" {
		return false
	}
	for _, attr := range p.attrs {
		switch {
		case isNamespaceAttribute(attr):
		case attr.Name.Space == wordNS && slices.Contains([]string{"rsidR", "rsidRDefault", "rsidP", "rsidRPr"}, attr.Name.Local):
		case attr.Name.Space == word2010NS && (attr.Name.Local == "paraId" || attr.Name.Local == "textId"):
		default:
			return false
		}
	}
	props := p.child("pPr")
	if countChild(p, "pPr") > 1 || props != nil && p.children[0] != props ||
		!smartArtMoveVisualProperties(props, true) ||
		!smartArtMoveVisualProperties(styles.defaults.child("pPrDefault").child("pPr"), false) {
		return false
	}
	styleID := props.child("pStyle").attr("val")
	if styleID == "" {
		styleID = styles.paragraph
	}
	if styleID != "" {
		style := styles.byID[styleID]
		if style == nil || !style.is("style") || style.attr("type") != "paragraph" || style.child("basedOn") != nil ||
			styleID != styles.paragraph && (styleID != "Normal" || !strings.EqualFold(style.child("name").attr("val"), "Normal")) ||
			countChild(style, "pPr") > 1 || !smartArtMoveVisualProperties(style.child("pPr"), false) {
			return false
		}
	}
	if isText {
		for _, child := range p.children {
			if child != props && !child.is("r") {
				return false
			}
		}
		for _, run := range view.Runs {
			if !run.Editable || run.Object != nil || run.Link != nil || run.Picture != nil {
				return false
			}
		}
	}
	return true
}

// Writer adds direct settings even to ordinary inline paragraphs. Permit the
// known visual properties without letting layout or numbering boundaries move.
func smartArtMoveVisualProperties(props *node, direct bool) bool {
	if props == nil {
		return true
	}
	if !onlyNamespaceAttributes(props) || strings.TrimSpace(props.text.String()) != "" {
		return false
	}
	seen := map[string]bool{}
	for _, child := range props.children {
		key := child.name.Local
		if child.name.Space != wordNS || seen[key] || len(child.children) != 0 || strings.TrimSpace(child.text.String()) != "" {
			return false
		}
		seen[key] = true
		switch key {
		case "rPr":
			if !direct || !onlyNamespaceAttributes(child) {
				return false
			}
		case "pStyle":
			if !direct || child.attr("val") == "" || !smartArtMoveWordFields(child, "val") {
				return false
			}
		case "widowControl", "autoSpaceDE", "suppressAutoHyphens", "bidi":
			value := child.attr("val")
			if !smartArtMoveWordFields(child, "val") || !slices.Contains([]string{"", "0", "1", "off", "on", "false", "true"}, value) ||
				key == "bidi" && !slices.Contains([]string{"0", "off", "false"}, value) {
				return false
			}
		case "jc":
			if !smartArtMoveWordFields(child, "val") || !slices.Contains([]string{"left", "start", "center", "right", "end"}, child.attr("val")) {
				return false
			}
		case "spacing":
			if !smartArtMoveWordFields(child, "before", "after", "line", "lineRule") ||
				!slices.Contains([]string{"", "auto", "atLeast", "exact"}, child.attr("lineRule")) {
				return false
			}
			for _, field := range []string{"before", "after", "line"} {
				if value := child.attr(field); value != "" {
					if _, err := strconv.Atoi(value); err != nil {
						return false
					}
				}
			}
		default:
			return false
		}
	}
	return true
}

func smartArtMoveWordFields(n *node, fields ...string) bool {
	for _, field := range n.attrs {
		if !isNamespaceAttribute(field) && (field.Name.Space != wordNS || !slices.Contains(fields, field.Name.Local)) {
			return false
		}
	}
	return true
}

func (p *documentPackage) moveSmartArtPlacement(t target, operation string) (replacement, error) {
	if t.moveUp == nil && t.moveDown == nil || !p.deletableSmartArtPlacement(t, p.localBasicProcess(t).process()) {
		return replacement{}, fmt.Errorf("protected or unsupported DOCX SmartArt movement")
	}
	return movePreservedParagraph(p.document, t, operation)
}
