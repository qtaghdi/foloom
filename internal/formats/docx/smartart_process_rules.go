package docx

import (
	"slices"
	"strings"
)

type processXMLRule struct {
	attributes string
	children   string
}

// Structural writes may copy or remove these subtrees. Keep the grammar
// limited to the Word and Writer Basic Process shapes covered by the fixture.
var processXMLRules = map[string]processXMLRule{
	"d:pt":             {"modelId type cxnId", "d:prSet d:spPr d:t"},
	"d:prSet":          {"phldrT presAssocID presName presStyleLbl presStyleIdx presStyleCnt", "d:presLayoutVars"},
	"d:presLayoutVars": {"", "d:dir d:resizeHandles d:bulletEnabled"},
	"d:dir":            {},
	"d:resizeHandles":  {"val", ""},
	"d:bulletEnabled":  {"val", ""},
	"d:spPr":           {},
	"d:t":              {"", "a:bodyPr a:lstStyle a:p"},
	"d:cxn":            {"modelId type srcId destId srcOrd destOrd presId parTransId sibTransId", ""},
	"s:sp":             {"modelId", "s:nvSpPr s:spPr s:style s:txBody s:txXfrm"},
	"s:nvSpPr":         {"", "s:cNvPr s:cNvSpPr"},
	"s:cNvPr":          {"id name", ""},
	"s:cNvSpPr":        {},
	"s:spPr":           {"", "a:xfrm a:prstGeom a:solidFill a:ln a:effectLst"},
	"s:style":          {"", "a:lnRef a:fillRef a:effectRef a:fontRef"},
	"s:txBody":         {"", "a:bodyPr a:lstStyle a:p"},
	"s:txXfrm":         {"", "a:off a:ext"},
	"a:xfrm":           {"", "a:off a:ext"},
	"a:off":            {"x y", ""},
	"a:ext":            {"cx cy", ""},
	"a:prstGeom":       {"prst", "a:avLst"},
	"a:avLst":          {"", "a:gd"},
	"a:gd":             {"fmla name", ""},
	"a:solidFill":      {"", "a:schemeClr a:srgbClr"},
	"a:schemeClr":      {"val", "a:tint a:hueOff a:satOff a:lumOff a:alphaOff"},
	"a:tint":           {"val", ""},
	"a:hueOff":         {"val", ""},
	"a:satOff":         {"val", ""},
	"a:lumOff":         {"val", ""},
	"a:alphaOff":       {"val", ""},
	"a:ln":             {"algn cap cmpd w", "a:solidFill a:noFill a:prstDash a:miter"},
	"a:noFill":         {},
	"a:prstDash":       {"val", ""},
	"a:miter":          {"lim", ""},
	"a:effectLst":      {},
	"a:lnRef":          {"idx", "a:scrgbClr"},
	"a:fillRef":        {"idx", "a:scrgbClr"},
	"a:effectRef":      {"idx", "a:scrgbClr"},
	"a:fontRef":        {"idx", "a:schemeClr a:srgbClr"},
	"a:srgbClr":        {"val", ""},
	"a:scrgbClr":       {"r g b", ""},
	"a:bodyPr":         {"anchor anchorCtr bIns lIns numCol rIns spcCol spcFirstLastPara tIns vert wrap", "a:noAutofit"},
	"a:noAutofit":      {},
	"a:lstStyle":       {},
	"a:p":              {"", "a:pPr a:r a:endParaRPr"},
	"a:pPr":            {"algn defTabSz indent lvl marL", "a:lnSpc a:spcBef a:spcAft a:buNone"},
	"a:lnSpc":          {"", "a:spcPct"},
	"a:spcBef":         {"", "a:spcPct"},
	"a:spcAft":         {"", "a:spcPct"},
	"a:spcPct":         {"val", ""},
	"a:buNone":         {},
	"a:r":              {"", "a:rPr a:t"},
	"a:rPr":            {"kern lang sz", "a:solidFill"},
	"a:endParaRPr":     {"kern lang sz", "a:solidFill"},
	"a:t":              {},
}

func processElementName(n *node) string {
	switch n.name.Space {
	case diagramNS:
		return "d:" + n.name.Local
	case smartArtDrawingNS:
		return "s:" + n.name.Local
	case drawingNS:
		return "a:" + n.name.Local
	default:
		return ""
	}
}

func processXMLToken(list, value string) bool {
	return value != "" && strings.Contains(" "+list+" ", " "+value+" ")
}

func supportedProcessXML(n *node, authored bool) bool {
	key := processElementName(n)
	rule, known := processXMLRules[key]
	if !known || (key != "a:t" && strings.TrimSpace(n.text.String()) != "") ||
		!authored && (key == "a:srgbClr" || (key == "a:rPr" || key == "a:endParaRPr") && len(n.children) != 0) {
		return false
	}
	for _, attr := range n.attrs {
		if isNamespaceAttribute(attr) ||
			(key == "a:t" && attr.Name.Space == "http://www.w3.org/XML/1998/namespace" && attr.Name.Local == "space" &&
				(attr.Value == "default" || attr.Value == "preserve")) {
			continue
		}
		if attr.Name.Space != "" || !processXMLToken(rule.attributes, attr.Name.Local) {
			return false
		}
	}
	if !knownProcessReferences(n, key) {
		return false
	}
	fields := strings.Fields(rule.children)
	seen := map[string]bool{}
	previous := -1
	for _, child := range n.children {
		name := processElementName(child)
		rank := slices.Index(fields, name)
		if rank < 0 || rank < previous || !supportedProcessXML(child, authored) {
			return false
		}
		previous = rank
		if name == "a:gd" {
			name += attribute(child, "", "name")
		}
		if seen[name] {
			return false
		}
		seen[name] = true
	}
	if seen["a:noFill"] && seen["a:solidFill"] || seen["a:schemeClr"] && seen["a:srgbClr"] {
		return false
	}
	return true
}

func knownProcessReferences(n *node, key string) bool {
	switch key {
	case "a:gd":
		switch attribute(n, "", "name") {
		case "adj":
			return attribute(n, "", "fmla") == "val 10000"
		case "adj1":
			return attribute(n, "", "fmla") == "val 60000"
		case "adj2":
			return attribute(n, "", "fmla") == "val 50000"
		default:
			return false
		}
	case "a:lnRef":
		idx := attribute(n, "", "idx")
		return idx == "0" || idx == "2"
	case "a:fillRef":
		return attribute(n, "", "idx") == "1"
	case "a:effectRef":
		return attribute(n, "", "idx") == "0"
	case "a:fontRef":
		return attribute(n, "", "idx") == "minor"
	case "a:srgbClr":
		val := attribute(n, "", "val")
		return val == processBoxColor || val == processArrowColor || val == processLabelColor
	case "a:schemeClr":
		val := attribute(n, "", "val")
		return val == "accent1" || val == "lt1"
	case "d:resizeHandles":
		return attribute(n, "", "val") == "exact"
	case "d:bulletEnabled":
		return attribute(n, "", "val") == "1"
	default:
		return true
	}
}
