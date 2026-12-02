package docx

import (
	"fmt"
	"strings"
)

func templateListLabel(kind string, compound bool, level int) string {
	if kind == "bullet" {
		return []string{"•", "◦", "▪"}[level%3]
	}
	if compound {
		return "%1.%2.%3.%4.%5.%6.%7.%8.%9."[:3*(level+1)]
	}
	return fmt.Sprintf("%%%d.", level+1)
}

// A portable template can be recreated with define_list. Keep imported IDs,
// style links, custom geometry, glyph fonts and override semantics in their
// original package. Writer's empty rPr and logical start edge are equivalent.
func portableListTemplate(abstract *node, levels map[int]listLevel) *ListTemplate {
	if len(levels) != 9 || countChild(abstract, "lvl") != 9 ||
		!portableListXML(abstract, "abstractNumId", "lvl multiLevelType nsid tmpl") {
		return nil
	}
	for _, name := range []string{"multiLevelType", "nsid", "tmpl"} {
		if child := abstract.child(name); child != nil && !portableListXML(child, "val", "") {
			return nil
		}
	}
	if kind := abstract.child("multiLevelType").attr("val"); kind != "" && kind != "multilevel" {
		return nil
	}
	kind, start := levels[0].kind, levels[0].start
	if start < 1 || start > listStartLimit(kind) {
		return nil
	}
	compound := kind != "bullet" && levels[1].text == templateListLabel(kind, true, 1)
	for _, n := range abstract.children {
		if !n.is("lvl") {
			continue
		}
		index := listInt(n.attr("ilvl"), -1)
		level := levels[index]
		layout := level.layout
		left := 720 + 360*index
		if index < 0 || level.kind != kind || level.text != templateListLabel(kind, compound, index) ||
			listInt(n.child("start").attr("val"), -1) != level.start || index > 0 && level.start != 1 ||
			layout == nil || layout.Left != left || layout.Hanging != 360 ||
			layout.Align != "left" || layout.Suffix != "tab" || layout.Tab == nil || *layout.Tab != left ||
			!portableListXML(n, "ilvl", "start numFmt lvlText lvlJc suff pPr rPr") {
			return nil
		}
		for _, name := range []string{"start", "numFmt", "lvlText", "lvlJc", "suff"} {
			if child := n.child(name); child != nil && (!portableListXML(child, "val", "") || child.attr("val") == "") {
				return nil
			}
		}
		if rPr := n.child("rPr"); rPr != nil && !portableListXML(rPr, "", "") {
			return nil
		}
		pPr := n.child("pPr")
		tabs, ind := pPr.child("tabs"), pPr.child("ind")
		tab := tabs.child("tab")
		if !portableListXML(pPr, "", "tabs ind") || !portableListXML(tabs, "", "tab") ||
			!portableListXML(tab, "val pos leader", "") || tab.attr("val") != "num" ||
			!portableListXML(ind, "left start hanging", "") {
			return nil
		}
	}
	return &ListTemplate{Kind: kind, Start: start, Compound: compound}
}

func portableListXML(n *node, attributes, children string) bool {
	if n == nil || strings.TrimSpace(n.text.String()) != "" {
		return false
	}
	for _, attr := range n.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS ||
			!strings.Contains(" "+attributes+" ", " "+attr.Name.Local+" ")) {
			return false
		}
	}
	for _, child := range n.children {
		if child.name.Space != wordNS || !strings.Contains(" "+children+" ", " "+child.name.Local+" ") ||
			child.name.Local != "lvl" && countChild(n, child.name.Local) != 1 {
			return false
		}
	}
	return true
}
