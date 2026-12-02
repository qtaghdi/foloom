package docx

import (
	"fmt"
	"strings"
)

const mathNS = "http://schemas.openxmlformats.org/officeDocument/2006/math"

type MathEdit struct {
	Action     string              `json:"action" jsonschema:"insert, insert_fraction, replace, replace_fraction, insert_root, replace_root, insert_matrix, edit_matrix_cell, edit_matrix_axis, insert_nested, edit_nested_leaf, move_display_up, move_display_down, or delete"`
	Matrix     [][]string          `json:"matrix,omitempty" jsonschema:"Two through four rows and columns of rectangular plain-text matrix entries"`
	MatrixCell *MathMatrixCellEdit `json:"matrixCell,omitempty"`
	MatrixAxis *MathMatrixAxisEdit `json:"matrixAxis,omitempty"`
	Nested     *MathNested         `json:"nested,omitempty"`
	NestedLeaf *MathNestedLeafEdit `json:"nestedLeaf,omitempty"`
	Expression string              `json:"expression,omitempty"`
	Fraction   *MathFraction       `json:"fraction,omitempty"`
}

type MathFraction struct {
	Numerator   string `json:"numerator"`
	Denominator string `json:"denominator"`
}

type ObjectInfo struct {
	RevisionReadOnly        string                `json:"revisionReadOnlyReason,omitempty"`
	MoveDisplayMathUp       bool                  `json:"moveDisplayMathUp,omitempty"`
	MoveDisplayMathDown     bool                  `json:"moveDisplayMathDown,omitempty"`
	SmartArtFrame           *SmartArtFrame        `json:"smartArtFrame,omitempty"`
	MoveSmartArtUp          bool                  `json:"moveSmartArtUp,omitempty"`
	MoveSmartArtDown        bool                  `json:"moveSmartArtDown,omitempty"`
	Checkbox                *bool                 `json:"checkbox,omitempty"`
	RepeatSection           *RepeatSectionPreview `json:"repeatSection,omitempty"`
	BoundControl            bool                  `json:"boundControl,omitempty"`
	ControlLock             string                `json:"controlLock,omitempty"`
	UnwrapEditable          bool                  `json:"unwrapEditable,omitempty"`
	MoveShapeUp             bool                  `json:"moveShapeUp,omitempty"`
	MoveShapeDown           bool                  `json:"moveShapeDown,omitempty"`
	MoveChartUp             bool                  `json:"moveChartUp,omitempty"`
	MoveChartDown           bool                  `json:"moveChartDown,omitempty"`
	ChartValueReadOnly      string                `json:"chartValueReadOnlyReason,omitempty"`
	ChartSeries             []ChartSeriesPreview  `json:"chartSeries,omitempty"`
	ChartCachedSeries       []ChartSeriesPreview  `json:"chartCachedSeries,omitempty"`
	ChartValues             []string              `json:"chartValues,omitempty"`
	DeleteEditable          bool                  `json:"deleteEditable,omitempty"`
	DateControl             *ControlDatePreview   `json:"dateControl,omitempty"`
	ChoiceControl           *ControlChoicePreview `json:"choiceControl,omitempty"`
	Date                    string                `json:"date,omitempty"`
	ImportedShape           *ImportedShapePreview `json:"importedShape,omitempty"`
	ShapeGroup              *ShapeGroupPreview    `json:"shapeGroup,omitempty"`
	noteID                  string
	Kind                    string            `json:"kind"`
	Author                  string            `json:"author,omitempty"`
	Label                   string            `json:"label,omitempty"`
	Text                    string            `json:"text,omitempty"`
	Editable                bool              `json:"editable"`
	Fraction                *MathFraction     `json:"fraction,omitempty"`
	Embedded                *EmbeddedPreview  `json:"embedded,omitempty"`
	SmartArt                *SmartArtPreview  `json:"smartArt,omitempty"`
	TextBoxSize             *TextBoxSizeEdit  `json:"textBoxSize,omitempty"`
	ChartFrame              *ChartFrame       `json:"chartFrame,omitempty"`
	RectangleResizeEditable bool              `json:"rectangleResizeEditable,omitempty"`
	Rectangle               *RectanglePreview `json:"rectangle,omitempty"`
	Line                    *LinePreview      `json:"line,omitempty"`
	Matrix                  [][]string        `json:"matrix,omitempty"`
	SquareRoot              string            `json:"squareRoot,omitempty"`
	NestedMath              *MathNested       `json:"nestedMath,omitempty"`
}

func editableMath(math *node) bool {
	if math.name.Space != mathNS || math.name.Local != "oMath" || !onlyNamespaceAttributes(math) || len(math.children) != 1 ||
		strings.TrimSpace(math.text.String()) != "" {
		return false
	}
	run := childNS(math, mathNS, "r")
	if run == nil || !onlyNamespaceAttributes(run) || len(run.children) != 1 || strings.TrimSpace(run.text.String()) != "" {
		return false
	}
	text := childNS(run, mathNS, "t")
	if text == nil || len(text.children) != 0 {
		return false
	}
	for _, a := range text.attrs {
		if !isNamespaceAttribute(a) && (a.Name.Space != "http://www.w3.org/XML/1998/namespace" || a.Name.Local != "space") {
			return false
		}
	}
	return true
}

func previewFraction(math *node, strict bool) *MathFraction {
	if math.name.Space != mathNS || math.name.Local != "oMath" || len(math.children) != 1 {
		return nil
	}
	fraction := childNS(math, mathNS, "f")
	if fraction == nil || len(fraction.children) != 2 {
		return nil
	}
	plain := func(n *node) bool {
		return onlyNamespaceAttributes(n) && strings.TrimSpace(n.text.String()) == ""
	}
	if strict && (!plain(math) || !plain(fraction)) {
		return nil
	}
	read := func(name string) string {
		arg := childNS(fraction, mathNS, name)
		if arg == nil || len(arg.children) != 1 {
			return ""
		}
		run := childNS(arg, mathNS, "r")
		if run == nil || len(run.children) != 1 {
			return ""
		}
		text := childNS(run, mathNS, "t")
		if text == nil || len(text.children) != 0 {
			return ""
		}
		value := text.text.String()
		if strict {
			if !plain(arg) || !plain(run) || !validMathText(value) {
				return ""
			}
			for _, attr := range text.attrs {
				if !isNamespaceAttribute(attr) && (attr.Name.Space != "http://www.w3.org/XML/1998/namespace" || attr.Name.Local != "space") {
					return ""
				}
			}
			return value
		}
		return reviewText(value, 1024)
	}
	numerator, denominator := read("num"), read("den")
	if strings.TrimSpace(numerator) == "" || strings.TrimSpace(denominator) == "" {
		return nil
	}
	return &MathFraction{Numerator: numerator, Denominator: denominator}
}

// Removing a whole equation must not discard formatting or any other
// payload that remains safe to preserve during a narrower text edit.
func removableStructuredMath(math *node) bool {
	if !plainMatrixElement(math, "oMath", 1) {
		return false
	}
	outer := math.children[0]
	switch outer.name.Local {
	case "f":
		num, den := nestedFractionNodes(outer)
		if nestedLeaf(num) != nil && nestedLeaf(den) != nil {
			return true
		}
	case "rad":
		if nestedLeaf(nestedRootNode(outer)) != nil {
			return true
		}
	case "m":
		_, valid := plainMatrixCells(math)
		return valid
	}
	_, num, den := nestedMathNodes(math)
	return num != nil && den != nil
}

// Writer exports standalone equations in a display paragraph. Target its
// single equation so writes retain the display wrapper and its justification.
func displayMathPayload(outer *node) *node {
	if outer.name.Space != mathNS || outer.name.Local != "oMathPara" ||
		!onlyNamespaceAttributes(outer) || strings.TrimSpace(outer.text.String()) != "" {
		return outer
	}
	children := outer.children
	if len(children) == 2 && plainMatrixElement(children[0], "oMathParaPr", 1) {
		alignment := children[0].children[0]
		if alignment.name.Space != mathNS || alignment.name.Local != "jc" ||
			len(alignment.children) != 0 || strings.TrimSpace(alignment.text.String()) != "" {
			return outer
		}
		for _, attr := range alignment.attrs {
			if !isNamespaceAttribute(attr) && (attr.Name.Space != mathNS || attr.Name.Local != "val") {
				return outer
			}
		}
		switch attribute(alignment, mathNS, "val") {
		case "", "left", "right", "center", "centerGroup":
			children = children[1:]
		default:
			return outer
		}
	}
	if len(children) == 1 && children[0].name.Space == mathNS && children[0].name.Local == "oMath" {
		return children[0]
	}
	return outer
}

func objectPreview(n *node) *ObjectInfo {
	if group := shapeGroupObject(n); group != nil {
		return group
	}
	if shape := importedShapeObject(n); shape != nil {
		return shape
	}
	if kind := tocObjectKind(n); kind != "" {
		return &ObjectInfo{Kind: kind, Text: reviewText(textContent(n), 1024)}
	}
	switch {
	case n.name.Space == mathNS && (n.name.Local == "oMath" || n.name.Local == "oMathPara"):
		n = displayMathPayload(n)
		out := &ObjectInfo{Kind: "math", Editable: editableMath(n) || previewFraction(n, true) != nil, Fraction: previewFraction(n, false)}
		if text := squareRootText(n); text != nil {
			out.SquareRoot, out.Editable = text.text.String(), true
		}
		if out.Matrix = matrixPreview(n); out.Matrix != nil {
			out.Editable = true
		}
		if out.NestedMath = nestedMathPreview(n); out.NestedMath != nil {
			out.Editable = true
		}
		if out.Editable && out.Fraction == nil && out.SquareRoot == "" && out.Matrix == nil && out.NestedMath == nil {
			out.Text = reviewText(childNS(childNS(n, mathNS, "r"), mathNS, "t").text.String(), 1024)
		}
		return out
	case dateFieldDisplayLayout(n) != "":
		return &ObjectInfo{Kind: "date_field", Text: reviewText(textContent(n), 1024)}
	case n.is("sdt"):
		props := n.child("sdtPr")
		lock, _ := controlLockMode(props)
		return &ObjectInfo{Kind: "control", Text: reviewText(textContent(n), 1024), Label: reviewText(props.child("alias").attr("val"), 160), ControlLock: lock}
	case n.is("object") || n.child("object") != nil:
		return &ObjectInfo{Kind: "embedded"}
	case n.is("pict") || n.child("pict") != nil:
		if n.has("txbxContent") {
			return &ObjectInfo{Kind: "textbox", Text: reviewText(textContent(n), 1024)}
		}
		return &ObjectInfo{Kind: "shape"}
	}
	if n.is("r") && (len(n.children) == 1 || len(n.children) == 2 && n.child("rPr") != nil) {
		for _, kind := range []string{"footnote", "endnote"} {
			if ref := n.child(kind + "Reference"); countChild(n, kind+"Reference") == 1 && !onOff(ref.attr("customMarkFollows"), false) {
				return &ObjectInfo{Kind: kind, noteID: ref.attr("id")}
			}
		}
	}
	drawing := n.child("drawing")
	if drawing == nil {
		return nil
	}
	container := childNS(drawing, drawingWordNS, "inline")
	if container == nil {
		container = childNS(drawing, drawingWordNS, "anchor")
	}
	graphic := childNS(childNS(container, drawingNS, "graphic"), drawingNS, "graphicData")
	switch attribute(graphic, "", "uri") {
	case drawingNS + "/chart", chartNS:
		return &ObjectInfo{Kind: "chart"}
	case drawingNS + "/diagram", diagramNS:
		return &ObjectInfo{Kind: "smartart"}
	case shapeGroupNS:
		return &ObjectInfo{Kind: "shape"}
	case shapeWordNS:
		if drawing.has("txbxContent") {
			return &ObjectInfo{Kind: "textbox", Text: reviewText(textContent(drawing), 1024)}
		}
		out := &ObjectInfo{Kind: "shape"}
		if rectangle := inspectInlineRectangle(container, graphic); rectangle != nil {
			out.Rectangle = &rectangle.RectanglePreview
		} else {
			out.Line = inspectInlineLine(container, graphic)
		}
		return out
	case pictureNS:
		return nil
	default:
		return &ObjectInfo{Kind: "drawing"}
	}
}

func validMathText(text string) bool {
	return validText(text) && len(text) <= 1024 && strings.TrimSpace(text) != ""
}

func mathTextRun(text string) string {
	return `<dwm:r><dwm:t xml:space="preserve">` + escapeText(text) + `</dwm:t></dwm:r>`
}

func mathReplacement(data []byte, t target, edit MathEdit) (replacement, error) {
	if edit.Action != "insert_nested" && edit.Nested != nil || edit.Action != "edit_nested_leaf" && edit.NestedLeaf != nil || (edit.Action == "insert_nested" || edit.Action == "edit_nested_leaf") && edit.Expression != "" {
		return replacement{}, fmt.Errorf("unexpected DOCX nested math fields")
	}
	fractionEdit := edit.Action == "insert_fraction" || edit.Action == "replace_fraction"
	if !fractionEdit && edit.Fraction != nil {
		return replacement{}, fmt.Errorf("unexpected DOCX fraction fields")
	}
	if (edit.Action != "insert_matrix" && edit.Matrix != nil) || (edit.Action != "edit_matrix_cell" && edit.MatrixCell != nil) || (edit.Action != "edit_matrix_axis" && edit.MatrixAxis != nil) ||
		((edit.Action == "insert_matrix" || edit.Action == "edit_matrix_cell" || edit.Action == "edit_matrix_axis") && edit.Expression != "") {
		return replacement{}, fmt.Errorf("unexpected DOCX matrix fields")
	}
	if edit.Action == "edit_matrix_cell" {
		return matrixCellReplacement(data, t, edit.MatrixCell)
	}
	if edit.Action == "edit_matrix_axis" {
		return matrixAxisReplacement(data, t, edit.MatrixAxis)
	}
	if edit.Action == "edit_nested_leaf" {
		return nestedLeafReplacement(data, t, edit.NestedLeaf)
	}
	if edit.Action == "delete" {
		if t.kind != "math_object" || !t.mathDeleteEditable || edit.Expression != "" {
			return replacement{}, fmt.Errorf("invalid DOCX equation removal")
		}
		return replacement{t.node.start, t.node.end, nil}, nil
	}
	if edit.Action == "replace_root" {
		text := squareRootText(t.node)
		if t.kind != "math_object" || text == nil || !validMathText(edit.Expression) ||
			strings.Contains(string(data[t.node.start:t.node.end]), "<!--") {
			return replacement{}, fmt.Errorf("protected or invalid DOCX square root")
		}
		return replaceTextNode(data, text, edit.Expression)
	}
	var contents string
	switch {
	case edit.Action == "insert_nested":
		var err error
		contents, err = nestedMathContents(edit.Nested)
		if err != nil {
			return replacement{}, err
		}
	case edit.Action == "insert_matrix":
		var err error
		contents, err = matrixContents(edit.Matrix)
		if err != nil {
			return replacement{}, err
		}
	case fractionEdit:
		fraction := edit.Fraction
		if edit.Expression != "" || fraction == nil || !validMathText(fraction.Numerator) || !validMathText(fraction.Denominator) {
			return replacement{}, fmt.Errorf("invalid DOCX fraction")
		}
		contents = `<dwm:f><dwm:num>` + mathTextRun(fraction.Numerator) + `</dwm:num><dwm:den>` + mathTextRun(fraction.Denominator) + `</dwm:den></dwm:f>`
	default:
		if !validMathText(edit.Expression) {
			return replacement{}, fmt.Errorf("invalid DOCX equation text")
		}
		contents = mathTextRun(edit.Expression)
		if edit.Action == "insert_root" {
			contents = `<dwm:rad><dwm:radPr><dwm:degHide dwm:val="1"/></dwm:radPr><dwm:deg/><dwm:e>` +
				contents + `</dwm:e></dwm:rad>`
		}
	}
	raw := `<dwm:oMath xmlns:dwm="` + mathNS + `">` + contents + `</dwm:oMath>`
	switch edit.Action {
	case "replace":
		if t.kind != "math_object" || !editableMath(t.node) || strings.Contains(string(data[t.node.start:t.node.end]), "<!--") {
			return replacement{}, fmt.Errorf("protected DOCX equation")
		}
		return replacement{t.node.start, t.node.end, []byte(raw)}, nil
	case "replace_fraction":
		if t.kind != "math_object" || previewFraction(t.node, true) == nil ||
			strings.Contains(string(data[t.node.start:t.node.end]), "<!--") {
			return replacement{}, fmt.Errorf("protected DOCX fraction")
		}
		return replacement{t.node.start, t.node.end, []byte(raw)}, nil
	case "insert", "insert_fraction", "insert_root", "insert_matrix", "insert_nested":
		p := t.paragraph
		if t.kind != "replace_paragraphs" || p == nil {
			return replacement{}, fmt.Errorf("DOCX equation requires an editable paragraph")
		}
		if strings.HasSuffix(string(data[p.start:p.inner]), "/>") {
			open, close := scopedOpening(p, data, false)
			return replacement{p.start, p.end, []byte(open + raw + close)}, nil
		}
		return replacement{p.endStart, p.endStart, []byte(raw)}, nil
	default:
		return replacement{}, fmt.Errorf("unsupported DOCX equation operation")
	}
}
