package pptx

import (
	"encoding/xml"
	"strconv"
	"strings"
	"unicode"
)

type plainShapeScan struct {
	appearance         ObjectPreview
	invalid            bool
	fill, line, preset bool
	style              bool
	runs               []plainRunScan
}

const maxShapePreviewRuns = 32

type plainRunScan struct {
	style               ObjectTextPreview
	direct, size, color bool
}

func newPlainShapeScan() *plainShapeScan {
	return &plainShapeScan{appearance: ObjectPreview{
		Fill: "transparent", Stroke: "transparent", TextColor: "#000000",
		Text: TextStyle{Size: 18}, Insets: [4]int{91440, 45720, 91440, 45720},
	}}
}

// The edit whitelist and preview whitelist serve different purposes. Reading
// a plain shape with direct styling does not make that styling editable.
func (s *plainShapeScan) visit(path []xml.Name, node xml.StartElement) {
	if s.invalid {
		return
	}
	key := plainShapePath(path)
	switch key {
	case "nvSpPr", "nvSpPr/nvPr", "nvSpPr/cNvSpPr", "nvSpPr/cNvSpPr/spLocks":
		return
	case "nvSpPr/cNvPr":
		s.invalid = activeLock(node, "hidden")
		return
	case "spPr/xfrm":
		s.invalid = !knownPreviewAttributes(node, func(name, value string) bool {
			return (name == "rot" && value == "0") || ((name == "flipH" || name == "flipV") && (value == "0" || value == "false"))
		})
		return
	case "spPr/xfrm/off", "spPr/xfrm/ext":
		// Geometry comes from the separately validated object transform.
		return
	case "spPr/prstGeom":
		s.invalid = s.preset || !knownPreviewAttributes(node, func(name, value string) bool {
			return name == "prst" && (value == "rect" || value == "ellipse")
		})
		s.preset = true
		return
	case "spPr/noFill", "spPr/solidFill/srgbClr":
		if s.fill {
			s.invalid = true
			return
		}
		s.fill = true
		if node.Name.Local == "srgbClr" {
			s.appearance.Fill = previewRGB(unqualifiedAttr(node, "val"))
			s.invalid = s.appearance.Fill == ""
		}
		return
	case "spPr/ln":
		s.appearance.StrokeWidth = 9525
		s.invalid = !knownPreviewAttributes(node, func(name, value string) bool {
			width, err := strconv.Atoi(value)
			if name != "w" || err != nil || width < 0 || width > 360000 {
				return false
			}
			s.appearance.StrokeWidth = width
			return true
		})
		return
	case "spPr/ln/noFill", "spPr/ln/solidFill/srgbClr":
		if s.line {
			s.invalid = true
			return
		}
		s.line = true
		if node.Name.Local == "srgbClr" {
			s.appearance.Stroke = previewRGB(unqualifiedAttr(node, "val"))
			s.invalid = s.appearance.Stroke == ""
		}
		return
	case "style":
		s.style = true
		return
	case "style/lnRef", "style/fillRef", "style/effectRef":
		s.invalid = unqualifiedAttr(node, "idx") != "0"
		return
	case "style/fontRef":
		index := unqualifiedAttr(node, "idx")
		s.invalid = index != "minor" && index != "major" && index != "none"
		return
	case "spPr/ln/prstDash":
		s.invalid = unqualifiedAttr(node, "val") != "solid"
		return
	case "txBody/bodyPr":
		s.invalid = !knownPreviewAttributes(node, s.bodyAttribute)
		return
	case "txBody/p/pPr":
		s.invalid = !knownPreviewAttributes(node, s.paragraphAttribute)
		return
	case "txBody/p/pPr/lnSpc/spcPct":
		s.invalid = unqualifiedAttr(node, "val") != "100000"
		return
	case "txBody/p/r":
		if len(s.runs) == maxShapePreviewRuns {
			s.invalid = true
			return
		}
		s.runs = append(s.runs, plainRunScan{style: ObjectTextPreview{Text: TextStyle{Size: 18}, TextColor: "#000000"}})
		return
	case "txBody/p/r/rPr":
		run := &s.runs[len(s.runs)-1]
		s.invalid = run.direct || !knownPreviewAttributes(node, run.textAttribute)
		run.direct = true
		return
	case "txBody/p/r/rPr/latin":
		family := unqualifiedAttr(node, "typeface")
		s.invalid = len(family) == 0 || len(family) > 64 || strings.ContainsFunc(family, func(char rune) bool {
			return !(unicode.IsLetter(char) || unicode.IsDigit(char) || char == ' ' || char == '-')
		})
		s.runs[len(s.runs)-1].style.FontFamily = family
		return
	case "txBody/p/r/rPr/solidFill/srgbClr":
		run := &s.runs[len(s.runs)-1]
		run.style.TextColor = previewRGB(unqualifiedAttr(node, "val"))
		s.invalid = run.color || run.style.TextColor == ""
		run.color = true
		return
	case "spPr", "spPr/prstGeom/avLst", "spPr/solidFill", "spPr/ln/solidFill", "spPr/effectLst",
		"txBody", "txBody/bodyPr/noAutofit", "txBody/lstStyle", "txBody/p", "txBody/p/pPr/buNone", "txBody/p/pPr/lnSpc",
		"txBody/p/r/t", "txBody/p/r/rPr/solidFill", "txBody/p/r/rPr/effectLst", "txBody/p/r/rPr/uFillTx":
		// Any unsupported descendant, including a color modifier, is refused.
		return
	case "txBody/p/endParaRPr", "txBody/p/endParaRPr/solidFill", "txBody/p/endParaRPr/solidFill/srgbClr",
		"txBody/p/endParaRPr/effectLst", "txBody/p/endParaRPr/uFillTx", "txBody/p/endParaRPr/latin":
		// A trailing paragraph marker has no glyph in a nonempty single run.
		return
	default:
		s.invalid = true
	}
}

func plainShapePath(path []xml.Name) string {
	var key strings.Builder
	for i, node := range path {
		want := drawingNS
		if i == 0 || path[0].Local == "nvSpPr" && i == 1 {
			want = presentationNS
		}
		if node.Space != want {
			return ""
		}
		if i != 0 {
			key.WriteByte('/')
		}
		key.WriteString(node.Local)
	}
	return key.String()
}

func knownPreviewAttributes(node xml.StartElement, visit func(name, value string) bool) bool {
	for _, attr := range node.Attr {
		if attr.Name.Space == "xmlns" || attr.Name.Local == "xmlns" {
			continue
		}
		if attr.Name.Space != "" || !visit(attr.Name.Local, attr.Value) {
			return false
		}
	}
	return true
}

func (s *plainShapeScan) bodyAttribute(name, value string) bool {
	switch name {
	case "wrap":
		s.appearance.NoWrap = value == "none"
		return value == "square" || value == "none"
	case "anchor":
		switch value {
		case "t":
			return true
		case "ctr":
			s.appearance.Vertical = "center"
			return true
		case "b":
			s.appearance.Vertical = "end"
			return true
		}
		return false
	case "lIns", "tIns", "rIns", "bIns":
		inset, err := strconv.Atoi(value)
		if err != nil || inset < 0 || inset > 3600000 {
			return false
		}
		s.appearance.Insets[strings.Index("ltrb", name[:1])] = inset
		return true
	default:
		return false
	}
}

func (s *plainShapeScan) paragraphAttribute(name, value string) bool {
	if name == "algn" {
		switch value {
		case "l":
			return true
		case "ctr":
			s.appearance.Horizontal = "center"
			return true
		case "r":
			s.appearance.Horizontal = "end"
			return true
		}
		return false
	}
	return (name == "indent" || name == "marL" || name == "marR") && value == "0"
}

func (run *plainRunScan) textAttribute(name, value string) bool {
	switch name {
	case "sz":
		size, err := strconv.Atoi(value)
		if err != nil || size%100 != 0 || size < 600 || size > 7200 {
			return false
		}
		run.size = true
		run.style.Text.Size = size / 100
		return true
	case "b", "i":
		on := value == "1" || value == "true"
		if name == "b" {
			run.style.Text.Bold = on
		} else {
			run.style.Text.Italic = on
		}
		return on || value == "0" || value == "false"
	case "lang", "altLang", "dirty", "err":
		return true
	case "u":
		return value == "none"
	case "strike":
		return value == "noStrike"
	default:
		return false
	}
}

func (member canvasMember) plainAppearance() *ObjectPreview {
	scan := member.preview
	if scan == nil || scan.invalid || !scan.preset || !scan.fill || !scan.line ||
		member.paragraphs > 1 || member.runs != len(scan.runs) {
		return nil
	}
	result := scan.appearance
	for _, run := range scan.runs {
		// A run with inherited font or paint stays in the fallback. Resolve
		// all runs together so the reader never sees only part of the text.
		if !run.direct || !run.size || scan.style && (!run.color || run.style.FontFamily == "") ||
			len(scan.runs) > 1 && (!run.color || run.style.FontFamily == "") {
			return nil
		}
		result.TextRuns = append(result.TextRuns, run.style)
	}
	if len(result.TextRuns) == 1 {
		run := result.TextRuns[0]
		result.Text, result.TextColor, result.FontFamily = run.Text, run.TextColor, run.FontFamily
		result.TextRuns = nil
	}
	switch {
	case member.preset == "rect" && member.textBox:
		result.Kind = "textBox"
	case member.preset == "rect":
		result.Kind = "rectangle"
	case member.preset == "ellipse" && !member.textBox:
		result.Kind = "ellipse"
	default:
		return nil
	}
	return &result
}
