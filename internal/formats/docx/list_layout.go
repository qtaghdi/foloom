package docx

import "strings"

func paragraphListIndent(ind *node) *ListIndent {
	if ind == nil {
		return nil
	}
	left := ind.attr("start")
	if left == "" {
		left = ind.attr("left")
	}
	result := ListIndent{Left: previewNumber(left, -14400, 14400), Hanging: previewNumber(ind.attr("hanging"), 0, 14400),
		FirstLine: previewNumber(ind.attr("firstLine"), 0, 14400)}
	for _, name := range []string{"leftChars", "startChars", "firstLineChars", "hangingChars"} {
		result.Unsupported = result.Unsupported || ind.attr(name) != ""
	}
	result.Unsupported = result.Unsupported || left != "" && result.Left == nil ||
		ind.attr("hanging") != "" && result.Hanging == nil || ind.attr("firstLine") != "" && result.FirstLine == nil ||
		result.Hanging != nil && result.FirstLine != nil
	if physical, logical := ind.attr("left"), ind.attr("start"); physical != "" && logical != "" && physical != logical {
		result.Unsupported = true
	}
	if result == (ListIndent{}) {
		return nil
	}
	return &result
}

func cascadeListIndent(current, override *ListIndent) *ListIndent {
	if current == nil || override == nil {
		if override != nil {
			return override
		}
		return current
	}
	merged := *current
	if override.Left != nil {
		merged.Left = override.Left
	}
	if override.FirstLine != nil || override.Hanging != nil {
		merged.FirstLine, merged.Hanging = override.FirstLine, override.Hanging
	}
	merged.Unsupported = current.Unsupported || override.Unsupported
	return &merged
}

// Admit only level geometry with unambiguous horizontal twip measurements.
// Character-based indents and additional tab arrangements keep their original XML.
func readListLevelLayout(level *node) *ListLevelLayout {
	for _, name := range []string{"pPr", "lvlJc", "suff"} {
		if countChild(level, name) > 1 {
			return nil
		}
	}
	props := level.child("pPr")
	ind := props.child("ind")
	if ind == nil || countChild(props, "ind") != 1 || countChild(props, "tabs") > 1 ||
		props.child("bidi") != nil || props.child("textDirection") != nil || props.child("mirrorIndents") != nil {
		return nil
	}
	if len(ind.children) != 0 || strings.TrimSpace(ind.text.String()) != "" {
		return nil
	}
	for _, a := range ind.attrs {
		if !isNamespaceAttribute(a) && (a.Name.Space != wordNS || a.Name.Local != "left" && a.Name.Local != "start" && a.Name.Local != "hanging") {
			return nil
		}
	}
	indent := paragraphListIndent(ind)
	if indent == nil || indent.Unsupported || indent.Left == nil || *indent.Left < 0 || indent.Hanging == nil {
		return nil
	}
	align := level.child("lvlJc").attr("val")
	switch align {
	case "", "start":
		align = "left"
	case "end":
		align = "right"
	case "left", "right", "center":
	default:
		return nil
	}
	suffix := level.child("suff").attr("val")
	switch suffix {
	case "":
		suffix = "tab"
	case "tab", "space", "nothing":
	default:
		return nil
	}
	var stop *int
	if tabs := props.child("tabs"); tabs != nil && len(tabs.children) != 0 {
		tab := tabs.children[0]
		position := previewNumber(tab.attr("pos"), 0, 28800)
		val := tab.attr("val")
		if len(tabs.children) != 1 || !tab.is("tab") || len(tab.children) != 0 || position == nil ||
			val != "num" && val != "left" && val != "start" || tab.attr("leader") != "" && tab.attr("leader") != "none" {
			return nil
		}
		stop = position
	}
	return &ListLevelLayout{Left: *indent.Left, Hanging: *indent.Hanging, Align: align, Suffix: suffix, Tab: stop}
}

func omitUnsupportedListTabPreview(lists []ListInfo, settings *node) {
	compat := settings.child("compat")
	for _, name := range []string{"doNotUseIndentAsNumberingTabStop", "noTabHangInd"} {
		if flag := compat.child(name); flag != nil && onOff(flag.attr("val"), true) {
			for i := range lists {
				list := &lists[i]
				list.Template = nil
				for i, level := range list.Levels {
					if level.Layout != nil && level.Layout.Suffix == "tab" {
						list.Levels[i].Layout = nil
					}
				}
			}
			return
		}
	}
}
