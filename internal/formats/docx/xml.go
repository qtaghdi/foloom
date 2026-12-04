package docx

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type node struct {
	parent                      *node
	source                      []byte
	name                        xml.Name
	attrs                       []xml.Attr
	start, inner, endStart, end int
	children                    []*node
	text                        strings.Builder
}

func parseXML(data []byte) (*node, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var root *node
	var stack []*node
	count := 0
	tokens := 0
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid OOXML: %w", err)
		}
		tokens++
		if tokens > 500000 {
			return nil, fmt.Errorf("OOXML token limit exceeded")
		}
		switch t := token.(type) {
		case xml.Directive:
			return nil, fmt.Errorf("XML directives are unsupported")
		case xml.ProcInst:
			if t.Target != "xml" || root != nil {
				return nil, fmt.Errorf("unsupported XML processing instruction")
			}
		case xml.StartElement:
			count++
			if len(stack) >= 64 || count > 100000 {
				return nil, fmt.Errorf("OOXML structure limit exceeded")
			}
			seenAttrs := map[xml.Name]bool{}
			for _, a := range t.Attr {
				if seenAttrs[a.Name] {
					return nil, fmt.Errorf("duplicate XML attribute")
				}
				seenAttrs[a.Name] = true
			}
			n := &node{name: t.Name, attrs: t.Attr, start: start, inner: int(decoder.InputOffset())}
			if len(stack) == 0 {
				if root != nil {
					return nil, fmt.Errorf("multiple XML roots")
				}
				root = n
				root.source = data
			} else {
				n.parent = stack[len(stack)-1]
				stack[len(stack)-1].children = append(stack[len(stack)-1].children, n)
			}
			stack = append(stack, n)
		case xml.EndElement:
			n := stack[len(stack)-1]
			n.endStart, n.end = start, int(decoder.InputOffset())
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				_, _ = stack[len(stack)-1].text.Write(t)
			} else if strings.TrimSpace(string(t)) != "" {
				return nil, fmt.Errorf("text outside XML root")
			}
		}
	}
	if root == nil || len(stack) != 0 {
		return nil, fmt.Errorf("incomplete XML")
	}
	return root, nil
}

func (n *node) is(local string) bool { return n.name.Space == wordNS && n.name.Local == local }
func (n *node) child(local string) *node {
	if n == nil {
		return nil
	}
	for _, c := range n.children {
		if c.is(local) {
			return c
		}
	}
	return nil
}
func (n *node) has(local string) bool {
	if n.is(local) {
		return true
	}
	for _, c := range n.children {
		if c.has(local) {
			return true
		}
	}
	return false
}
func (n *node) attr(local string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.attrs {
		if a.Name.Space == wordNS && a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}
func textContent(n *node) string {
	if n.is("tab") {
		if n.parent != nil && n.parent.is("r") {
			return "\t"
		}
		return ""
	}
	if n.is("br") && (n.attr("type") == "" || n.attr("type") == "textWrapping") {
		return "\n"
	}
	if n.is("t") {
		return n.text.String()
	}
	var result strings.Builder
	for _, c := range n.children {
		result.WriteString(textContent(c))
	}
	return result.String()
}
func validText(s string) bool {
	if !utf8.ValidString(s) || len(s) > maxTextBytes || strings.ContainsAny(s, "\r\n\t") {
		return false
	}
	for _, r := range s {
		if !(r >= 0x20 && r <= 0xD7FF || r >= 0xE000 && r <= 0xFFFD || r >= 0x10000 && r <= 0x10FFFF) {
			return false
		}
	}
	return true
}
func escapeText(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

type target struct {
	mathDeleteEditable         bool
	chartWidthLimit            int
	bodyControlInsertable      bool
	pictureOffsetLimit         *int
	pictureVerticalOffsetLimit *int
	importedPictureOffset      *node
	importedPictureAlign       *node
	restoreImportedInline      bool

	moveCaptionPreviousCell, moveCaptionNextCell *node

	trackableParagraphBreak        bool
	trackableParagraphMerge        bool
	pictureCellCaption             bool
	moveCaption                    *node
	squareWrap                     bool
	splitNoteParagraph             bool
	splitSectionParagraph          bool
	splitLayoutParagraph           bool
	mergeSectionPrevious           *node
	leadingSplitPageBreak          bool
	inheritedSplitPageBreak        bool
	picturePlacement               string
	tableCaptionInsertable         bool
	tableCaptionReference          tableCaptionReference
	tableCaptionReferenceProtected bool
	refreshableBookmarkRef         bool
	linkAnchorEditable             bool
	pictureAlign                   string
	alignmentTrackable             bool
	trackable                      bool
	boldTrackable                  bool
	textStories                    [][]*node
	complexDate                    *complexDateCache
	bookmarkResult                 *node
	bookmarkReferenceKind          string
	plainBookmarkReference         bool
	moveUp, moveDown               *node
	paragraph, run                 *node
	node                           *node
	text, kind                     string
}

func inspect(data []byte, sessionID string, revision uint64) ([]Block, map[string]target, bool, error) {
	root, err := parseXML(data)
	if err != nil {
		return nil, nil, false, err
	}
	return inspectDocument(root, sessionID, revision, previewStyles{})
}

func inspectDocument(root *node, sessionID string, revision uint64, styles previewStyles) ([]Block, map[string]target, bool, error) {
	if !root.is("document") || root.child("body") == nil {
		return nil, nil, false, fmt.Errorf("DOCX requires a transitional Word document body")
	}
	body := root.child("body")
	boxesLinked := bytes.Contains(root.source, []byte("linkedTxbx")) && hasLinkedTextBox(root)
	protected := map[*node]bool{}
	fieldDepth := 0
	var markFields func(*node)
	markFields = func(n *node) {
		if (n.is("p") || n.is("sdt")) && fieldDepth > 0 {
			protected[n] = true
		}
		if n.is("fldChar") {
			switch n.attr("fldCharType") {
			case "begin":
				fieldDepth++
			case "end":
				if fieldDepth > 0 {
					fieldDepth--
				}
			default:
				if fieldDepth == 0 {
					fieldDepth = 1
				}
			}
		}
		if n.is("r") && fieldDepth > 0 {
			protected[n] = true
		}
		for _, c := range n.children {
			markFields(c)
		}
	}
	markFields(body)
	anchors := paragraphAnchors(root)
	targets := map[string]target{}
	blocks := []Block{}
	bodyParagraphs := map[*node]*Paragraph{}
	unsupported := false
	counter := 0
	id := func() string {
		counter++
		return sessionID + ":" + strconv.FormatUint(revision, 10) + ":" + strconv.Itoa(counter)
	}
	squareWrapChecked := false
	var picturePage PageLayout
	picturePageChecked, picturePageValid := false, false
	var pictureRanges map[*node]bool
	pictureRangesChecked, pictureRangesValid := false, false
	var mathRanges map[*node]bool
	var mathRangesChecked, mathRangesValid bool
	var figureBookmarks *bookmarkIndex
	var referenceRanges map[*node]bool
	var referenceRangesChecked, referenceRangesValid bool
	var chartRanges map[*node]bool
	var chartRangesChecked, chartRangesValid bool
	var reviewRanges map[*node]bool
	var reviewRangesChecked, reviewRangesValid bool
	canReviewStoredText := func(p *node) bool {
		if !reviewRangesChecked {
			reviewRanges, reviewRangesValid = contentControlRanges(body)
			reviewRangesChecked = true
		}
		return reviewRangesValid && !reviewRanges[p]
	}
	var paragraph func(*node, bool, bool, string, int) Paragraph
	paragraph = func(p *node, allowed, allowCellCaption bool, kind string, chartWidthLimit int) Paragraph {
		allowed = allowed && !protected[p]
		if strings.TrimSpace(p.text.String()) != "" {
			allowed = false
			unsupported = true
		}
		out := Paragraph{ID: id(), Anchor: anchors[p], Runs: []Run{}}
		var trailingBreak *node
		if kind == "replace_run_text" {
			trailingBreak = trailingLayoutBreak(p)
			if trailingBreak != nil {
				out.PageBreakAfter = trailingBreak.attr("type") == "page"
				out.ColumnBreakAfter = trailingBreak.attr("type") == "column"
			}
		}
		props := p.child("pPr")
		styleID := props.child("pStyle").attr("val")
		if styleText(styleID, true) {
			out.StyleID = styleID
		}
		if style := styles.byID[styleID]; style == nil || style.attr("type") != "paragraph" {
			styleID = styles.paragraph
		}
		layout := ParagraphLayout{}
		var baseRun Run
		directRun(&baseRun, styles.defaults.child("rPrDefault").child("rPr"))
		listID, listLevel := -1, 0
		var inheritedListIndent *ListIndent
		applyParagraph := func(props *node) {
			inheritedListIndent = cascadeListIndent(inheritedListIndent, paragraphListIndent(props.child("ind")))
			if numbering := props.child("numPr"); numbering != nil {
				// Direct formatting can override the level while inheriting the
				// numbering instance from the paragraph's style, or vice versa.
				if id := listInt(numbering.child("numId").attr("val"), -1); id >= 0 {
					listID = id
				}
				if level := listInt(numbering.child("ilvl").attr("val"), -1); level >= 0 && level <= 8 {
					listLevel = level
				}
			}
			applyParagraphPreview(&layout, props)
			if level := paragraphOutlineLevel(props); level != nil {
				out.OutlineLevel = level
			}
			if br := props.child("pageBreakBefore"); br != nil {
				out.PageBreakBefore = onOff(br.attr("val"), true)
			}
		}
		applyParagraph(styles.defaults.child("pPrDefault").child("pPr"))
		chain := styles.chain(styleID, "paragraph")
		for i := len(chain) - 1; i >= 0; i-- {
			applyParagraph(chain[i].child("pPr"))
			styleRun(&baseRun, chain[i].child("rPr"))
		}
		inheritedPageBreakBefore := out.PageBreakBefore
		applyParagraph(props)
		layout.resolveParagraphIndent()
		if listID >= 0 {
			out.List = &ParagraphList{ID: listID}
			if listID != 0 {
				out.List.Level = listLevel
				if listInt(props.child("numPr").child("numId").attr("val"), 0) == 0 {
					out.InheritedListIndent = inheritedListIndent
				}
			}
		}
		out.DirectListIndent = paragraphListIndent(props.child("ind"))
		out.OutlineOverride = paragraphOutlineLevel(props)
		if hasParagraphLayout(layout) {
			out.Layout = &layout
		}
		if allowed {
			if list := writerCaptionList(p, root.source); list != nil {
				runID := id()
				out.Runs = []Run{{ID: runID, Object: &ObjectInfo{Kind: list.kind, Text: list.text, Editable: true}}}
				targets[runID] = target{node: p, paragraph: p, kind: list.kind}
				return out
			}
		}
		var complexField, figureField *complexFieldResult
		if allowed && p.has("fldChar") {
			if field, bookmark, _ := writerFigureCaption(p, root.source); field != nil {
				if bookmark == nil {
					figureField = field
				} else {
					if figureBookmarks == nil {
						index := readBookmarks(root)
						figureBookmarks = &index
					}
					if figureBookmarks.safeStart(bookmark) {
						figureField = field
					}
				}
			}
			if figureField == nil {
				complexField = findComplexFieldResult(p, root.source)
			}
		}
		complexDate := findComplexDateCache(complexField, root.source)
		var referenceKind, referenceName string
		var referenceLinked bool
		if complexField != nil {
			kind, name, linked := bookmarkFieldInstruction(complexField.instruction)
			if name != "" {
				referenceKind, referenceName, referenceLinked = kind, name, linked
			}
		}
		hiddenField := figureField
		editableReferenceText := false
		if referenceName != "" {
			hiddenField = complexField
			if hasSeparateReferenceText(p, complexField, root.source) {
				if !referenceRangesChecked {
					referenceRanges, referenceRangesValid = bodyRangeBlocksExcept(body, nil)
					referenceRangesValid = referenceRangesValid && !body.has("permStart") && !body.has("permEnd")
					referenceRangesChecked = true
				}
				editableReferenceText = referenceRangesValid && !referenceRanges[p]
			}
		}
		// Fields and tracked changes can span runs. Fail closed for the paragraph.
		for _, name := range []string{"fldChar", "instrText", "fldSimple", "ins", "del", "moveFrom", "moveTo", "sdt", "rPrChange", "pPrChange"} {
			if p.has(name) {
				allowed = false
			}
		}
		reviewable := kind == "replace_run_text" && p.parent == body && !protected[p]
		if reviewable && (p.has("ins") || p.has("del")) {
			for _, name := range []string{"fldChar", "instrText", "delInstrText", "fldSimple", "moveFrom", "moveTo", "sdt",
				"pPrChange", "rPrChange", "commentRangeStart", "commentRangeEnd", "bookmarkStart", "bookmarkEnd"} {
				if p.has(name) {
					reviewable = false
					break
				}
			}
			if props := p.child("pPr"); props != nil && (props.has("ins") || props.has("del")) {
				reviewable = false
			}
		}
		formatReviewable := reviewable && p.has("rPrChange")
		if formatReviewable {
			for _, name := range []string{"fldChar", "instrText", "delInstrText", "fldSimple", "ins", "del", "moveFrom", "moveTo", "sdt",
				"pPrChange", "sectPr", "commentRangeStart", "commentRangeEnd", "commentReference", "bookmarkStart", "bookmarkEnd", "drawing"} {
				if p.has(name) {
					formatReviewable = false
					break
				}
			}
		}
		trackableParagraph := allowed && reviewable
		for _, name := range []string{"commentRangeStart", "commentRangeEnd", "commentReference", "bookmarkStart", "bookmarkEnd"} {
			if p.has(name) {
				trackableParagraph = false
				break
			}
		}
		boldTrackableParagraph := trackableParagraph && !p.has("drawing") && !p.has("sectPr") && !p.has("delInstrText")
		for _, r := range p.children {
			if r.is("pPr") {
				continue
			}
			if hiddenField != nil && r != hiddenField.run && slices.Contains(hiddenField.runs, r) {
				id() // Reserve the existing ordinal for subsequent projected targets.
				continue
			}
			if !r.is("r") {
				if r.is("bookmarkStart") || r.is("bookmarkEnd") || r.is("commentRangeStart") || r.is("commentRangeEnd") {
					continue
				}
				run := Run{ID: id(), Text: textContent(r), Object: objectPreview(r)}
				if run.Object != nil && run.Object.Kind == "math" && run.Object.Editable && allowed && !protected[r] && !bytes.Contains(root.source[r.start:r.end], []byte("<!--")) {
					math := displayMathPayload(r)
					if math == r || p.parent == body {
						run.Object.DeleteEditable = editableMath(r)
						if p.parent == body && removableStructuredMath(r) {
							if !mathRangesChecked {
								mathRanges, mathRangesValid = contentControlRanges(body)
								mathRangesChecked = true
							}
							run.Object.DeleteEditable = mathRangesValid && !mathRanges[p]
						}
						targets[run.ID] = target{node: math, paragraph: p, kind: "math_object", mathDeleteEditable: run.Object.DeleteEditable}
					}
				}
				if run.Object != nil && run.Object.Editable && targets[run.ID].kind != "math_object" {
					run.Object.Editable = false
				}
				if r.is("ins") || r.is("del") || r.is("moveFrom") || r.is("moveTo") {
					change := reviewTextRevision(r, root.source)
					if change == nil {
						change = protectedTextRevision(r)
					} else if reviewable && canReviewStoredText(p) {
						change.Editable = true
						targets[run.ID] = target{node: r, paragraph: p, kind: "tracked_text"}
					} else {
						change.RevisionReadOnly = "protected_context"
					}
					run.Object = change
				}
				if r.is("sdt") && reviewable && p.parent == body && !p.has("ins") && !p.has("del") &&
					!p.has("fldSimple") && !p.has("fldChar") && !p.has("moveFrom") && !p.has("moveTo") {
					if texts, value, bound := plainControlText(r, root.source); len(texts) != 0 {
						kind := "update_control_text"
						if bound {
							kind = "bound_control_text"
						}
						run.Object.Text, run.Object.Editable = value, !bound
						targets[run.ID] = target{node: r, text: value, paragraph: p, kind: kind, textStories: [][]*node{texts}}
					} else if check := checkboxControlNodes(r, root.source); check != nil {
						targets[run.ID] = target{node: r, paragraph: p, kind: "update_control_checkbox"}
					} else if date, _ := dateControlNodes(r, root.source); date != nil {
						targets[run.ID] = target{node: r, text: strings.TrimSuffix(date.attr("fullDate"), controlDateSuffix), paragraph: p, kind: "update_control_date"}
					} else if choice := choiceControlNodes(r, root.source); choice != nil {
						targets[run.ID] = target{node: r, text: choice.Value, paragraph: p, kind: "update_control_choice"}
					}
				}
				if r.is("hyperlink") {
					targets[run.ID] = target{node: r, paragraph: p, kind: "hyperlink", linkAnchorEditable: allowed && p.parent == body &&
						attribute(r, officeRelNS, "id") == "" && strings.TrimSpace(run.Text) != "" && allowPlainHyperlink(r, plainHyperlinkRun)}
				} else if fieldKind, name, linked := bookmarkFieldTarget(r); name != "" {
					if !linked {
						base := baseRun
						base.ID, base.Text = run.ID, run.Text
						run = base
						properties := r.children[0].child("rPr")
						characterStyles := styles.chain(properties.child("rStyle").attr("val"), "character")
						for i := len(characterStyles) - 1; i >= 0; i-- {
							styleRun(&run, characterStyles[i].child("rPr"))
						}
						directRun(&run, properties)
					}
					targets[run.ID] = target{node: r, paragraph: p, kind: "bookmark_ref", text: name, bookmarkReferenceKind: fieldKind, plainBookmarkReference: !linked,
						refreshableBookmarkRef: fieldKind == "REF" && !protected[p] && canRefreshBookmarkReference(r, root.source)}
				} else if run.Object != nil && run.Object.Kind == "date_field" && !protected[p] && dateFieldCache(r, root.source) != nil {
					run.Object.Editable = true
					targets[run.ID] = target{node: r, paragraph: p, kind: "date_field"}
				} else if run.Object != nil && !protected[p] && tocCacheRun(r, root.source) != nil {
					run.Object.Editable = true
					targets[run.ID] = target{node: r, paragraph: p, kind: run.Object.Kind}
				} else {
					unsupported = true
				}
				out.Runs = append(out.Runs, run)
				continue
			}
			if r.child("commentReference") != nil && len(r.children) == 1 {
				continue
			}
			texts := []*node{}
			plain := strings.TrimSpace(r.text.String()) == ""
			for _, c := range r.children {
				if c.is("t") {
					texts = append(texts, c)
				} else if !(c.is("rPr") || plainLineBreak(c) || plainTab(c)) {
					plain = false
				}
			}
			editable := (allowed || editableReferenceText && r != complexField.run) && !protected[r] && plain
			for _, text := range texts {
				editable = editable && len(text.children) == 0
				if len(texts) != 1 || r.has("br") || r.has("tab") {
					editable = editable && plainTextAttributes(text)
				}
			}
			if len(texts) != 1 || r.has("br") || r.has("tab") {
				props := 0
				for _, child := range r.children {
					if child.is("rPr") {
						props++
					}
				}
				if props > 1 || strings.Contains(string(root.source[r.start:r.end]), "<!--") {
					editable = false
				}
			}
			text := textContent(r)
			if !validInlineText(text) {
				editable = false
			}
			run := baseRun
			run.ID, run.Text, run.Editable = id(), text, editable
			if !editable {
				run.Object = objectPreview(r)
				if complexDate != nil && complexDate.run == r {
					run.Object = &ObjectInfo{Kind: "date_field", Text: text, Editable: true}
					targets[run.ID] = target{node: r, paragraph: p, kind: "date_field", complexDate: complexDate}
				}
				if referenceName != "" && complexField.run == r {
					targets[run.ID] = target{node: r, paragraph: p, kind: "bookmark_ref", text: referenceName,
						bookmarkReferenceKind: referenceKind, plainBookmarkReference: !referenceLinked, bookmarkResult: complexField.text, refreshableBookmarkRef: referenceKind == "REF"}
				}
				if run.Object != nil && run.Object.ImportedShape != nil && run.Object.ImportedShape.Anchor != nil &&
					allowed && !protected[r] && p.parent == body {
					targets[run.ID] = target{node: r, run: r, paragraph: p, kind: "shape_anchor"}
				}
				if run.Object != nil && run.Object.Kind == "embedded" && embeddedObject(r) != nil {
					kind := "embedded_preview"
					if allowed && !protected[r] && p.parent == body {
						kind = "update_embedded_package"
					}
					targets[run.ID] = target{node: r, run: r, paragraph: p, kind: kind}
				}
				if run.Object != nil && run.Object.Kind == "smartart" && allowed && !protected[r] && p.parent == body &&
					countChild(r, "drawing") == 1 && (len(r.children) == 1 || len(r.children) == 2 && r.child("rPr") != nil) {
					targets[run.ID] = target{node: r, run: r, paragraph: p, kind: "smartart_text"}
				}
				if run.Object != nil && run.Object.Kind == "chart" && allowed && !protected[r] &&
					countChild(r, "drawing") == 1 && (len(r.children) == 1 || len(r.children) == 2 && r.child("rPr") != nil) {
					chart := target{node: r, run: r, paragraph: p, kind: "chart", chartWidthLimit: chartWidthLimit}
					if p.parent == body || chartInSupportedCell(chart, root.source, styles, &out) {
						targets[run.ID] = chart
					}
				}
				if run.Object != nil && run.Object.Rectangle != nil && allowed && !protected[r] && p.parent == body &&
					countChild(r, "drawing") == 1 && (len(r.children) == 1 || len(r.children) == 2 && r.child("rPr") != nil) &&
					!strings.Contains(string(root.source[r.start:r.end]), "<!--") {
					run.Object.Editable = true
					run.Object.RectangleResizeEditable = rectangleForRun(r).canResize(root.source)
					targets[run.ID] = target{node: r, run: r, paragraph: p, kind: "inline_rectangle"}
				}
				if run.Object != nil && run.Object.Line != nil && allowed && !protected[r] && p.parent == body &&
					countChild(r, "drawing") == 1 && (len(r.children) == 1 || len(r.children) == 2 && r.child("rPr") != nil) &&
					!strings.Contains(string(root.source[r.start:r.end]), "<!--") {
					_, outer, inner := inlineLineSizeNodes(r)
					if canResizeShape(root.source, outer, inner) {
						run.Object.Editable = true
						targets[run.ID] = target{node: r, run: r, paragraph: p, kind: "inline_line"}
					}
				}
				if stories := textBoxStories(r); len(stories) != 0 {
					var imported *ImportedShapePreview
					if run.Object != nil {
						imported = run.Object.ImportedShape
					}
					run.Object = &ObjectInfo{Kind: "textbox", Text: reviewText(textContent(stories[0]), 1024), ImportedShape: imported}
					if allowed && !protected[r] && p.parent == body && !boxesLinked {
						if nodes, text := plainTextBoxStories(stories, root.source); len(nodes) != 0 {
							run.Object.Text, run.Object.Editable = text, true
							targets[run.ID] = target{node: r, run: r, paragraph: p, text: text, kind: "update_textbox_text", textStories: nodes}
						}
					}
				}
			}
			if len(texts) == 0 && r.child("br") == trailingBreak && trailingBreak != nil &&
				(len(r.children) == 1 || len(r.children) == 2 && r.child("rPr") != nil) {
				continue
			}
			runProps := r.child("rPr")
			characters := styles.chain(runProps.child("rStyle").attr("val"), "character")
			for i := len(characters) - 1; i >= 0; i-- {
				styleRun(&run, characters[i].child("rPr"))
			}
			base := run
			run.BaseStyle = &InlineStyle{Bold: &base.Bold, Italic: &base.Italic, Underline: &base.Underline, Strike: &base.Strike, Color: base.Color, Font: base.Font, EastAsiaFont: base.EastAsiaFont, Highlight: base.Highlight, Vertical: base.Vertical}
			if base.SizeHalfPoints != 0 {
				run.BaseStyle.SizeHalfPoints = &base.SizeHalfPoints
			}
			if id := runProps.child("rStyle").attr("val"); styleText(id, true) {
				run.CharacterStyleID = id
			}
			directRun(&run, runProps)
			if !editable && runProps.child("rPrChange") != nil {
				if change, _ := runFormatRevision(r, root.source); change != nil {
					canReview := formatReviewable && !protected[r]
					run.Object = formatRevisionPreview(change, text, canReview)
					if canReview {
						targets[run.ID] = target{node: change, run: r, paragraph: p, kind: "tracked_format"}
					}
				}
			}
			run.Trackable = trackableParagraph && editable && trackableRun(r, texts, root.source)
			run.BoldTrackable = boldTrackableParagraph && run.Trackable && (runProps == nil || safeRunRevisionProperties(runProps, nil))
			run.ParagraphStyleOnly = editable && (runProps == nil || len(runProps.attrs) == 0 && len(runProps.children) == 0 && strings.TrimSpace(runProps.text.String()) == "")
			out.Runs = append(out.Runs, run)
			if allowed && !protected[r] && p.parent == body && run.Object != nil && (run.Object.Kind == "footnote" || run.Object.Kind == "endnote") && run.Object.noteID != "" {
				targets[run.ID] = target{node: r, run: r, paragraph: p, kind: run.Object.Kind}
			}
			if !editable && r.child("drawing") != nil && targets[run.ID].kind == "" {
				picture := target{node: r, run: r, paragraph: p, kind: "picture"}
				if allowed && allowCellCaption && !protected[r] && out.List == nil &&
					!out.PageBreakBefore && plainVisualParagraphProperties(p) && singleDrawingParagraph(picture, root.source) {
					picture.pictureCellCaption = true
				}
				if allowed && !protected[r] && p.parent == body && out.List == nil && !out.PageBreakBefore && !out.PageBreakAfter {
					picture.pictureAlign = pictureParagraphAlignment(picture, root.source, layout)
					picture.picturePlacement = supportedPicturePlacement(picture, root.source, layout)
					var imported *node
					var importedX int
					var importedAlign *node
					var importedSquare string
					if picture.picturePlacement == "" {
						frame := importedPictureFrame(picture, root.source, layout)
						imported, importedX = importedPictureOffset(frame, root.source)
						importedAlign, importedSquare = importedPictureSquareAlignment(frame, root.source)
					}
					if picture.picturePlacement != "" || imported != nil || importedAlign != nil {
						if !picturePageChecked {
							picturePage, picturePageValid = pictureColumnPage(body)
							picturePageChecked = true
						}
						if picturePageValid {
							xLimit, yLimit := pictureOffsetLimits(picture, picturePage)
							if imported != nil {
								y := pictureVerticalOffset(imported.parent.parent)
								if xLimit != nil && yLimit != nil && y != nil && importedX <= *xLimit && *y <= *yLimit {
									picture.picturePlacement = "floating_offset"
									picture.importedPictureOffset = imported
									picture.pictureOffsetLimit, picture.pictureVerticalOffsetLimit = xLimit, yLimit
								}
							} else if importedAlign == nil {
								picture.pictureOffsetLimit, picture.pictureVerticalOffsetLimit = xLimit, yLimit
								if !squareWrapChecked {
									squareWrapChecked = true
									picture.squareWrap = canSquareWrapPicture(picture, root.source, picturePage, false)
								}
							} else if !squareWrapChecked {
								squareWrapChecked = true
								picture.squareWrap = canSquareWrapPicture(picture, root.source, picturePage, true)
								if picture.squareWrap {
									picture.picturePlacement = importedSquare
									picture.importedPictureAlign = importedAlign
								}
							}
						}
					}
				}
				if picture.importedPictureOffset != nil || picture.importedPictureAlign != nil {
					if !pictureRangesChecked {
						pictureRanges, pictureRangesValid = contentControlRanges(body)
						pictureRangesChecked = true
					}
					picture.restoreImportedInline = pictureRangesValid && !pictureRanges[p]
				}
				targets[run.ID] = picture
			}
			if editable {
				textNode := r
				if len(texts) == 1 && !r.has("br") && !r.has("tab") {
					textNode = texts[0]
				}
				targets[run.ID] = target{node: textNode, text: text, kind: kind, paragraph: p, run: r, trackable: run.Trackable, boldTrackable: run.BoldTrackable}
			} else {
				unsupported = true
			}
		}
		// A genuinely empty paragraph needs an insertion target even when Word
		// stored no run. Never synthesize one around unsupported child content.
		if allowed && len(out.Runs) == 0 && (len(p.children) == 0 || len(p.children) == 1 && p.child("pPr") != nil) {
			run := baseRun
			run.ID, run.Editable = id(), true
			run.ParagraphStyleOnly = true
			out.Runs = append(out.Runs, run)
			targets[run.ID] = target{node: p, kind: kind, paragraph: p}
		}
		out.StructureEditable = allowed && structuralParagraph(p, root.source)
		for _, run := range out.Runs {
			out.StructureEditable = out.StructureEditable && run.Editable
		}
		out.AlignmentRevision = paragraphAlignmentRevisionPreview(p, root.source, reviewable)
		out.AlignmentTrackable = reviewable && out.StructureEditable && plainParagraphAlignment(props)
		var layoutSplitRun *node
		if out.AlignmentRevision != nil && out.AlignmentRevision.Editable {
			targets[out.ID] = target{node: props.child("pPrChange"), paragraph: p, kind: "tracked_alignment"}
		} else if out.StructureEditable {
			targets[out.ID] = target{node: p, paragraph: p, text: textContent(p), kind: "replace_paragraphs", alignmentTrackable: out.AlignmentTrackable}
		} else if allowed && p.parent == body && (out.PageBreakBefore || props.child("pageBreakBefore") != nil) {
			targets[out.ID] = target{node: p, paragraph: p, text: textContent(p), kind: "update_boundary"}
			if out.PageBreakBefore && !out.PageBreakAfter && !out.ColumnBreakAfter && out.List == nil {
				layoutSplitRun = layoutStartingSplitRun(p, root.source)
			}
		} else if allowed && p.parent == body && props.child("sectPr") != nil {
			targets[out.ID] = target{node: p, paragraph: p, kind: "update_section_boundary"}
			if out.List == nil && sectionEndingSplitAllowed(p, root.source) {
				for index := range out.Runs {
					run := &out.Runs[index]
					if t := targets[run.ID]; t.kind == "replace_run_text" && splittableTextRun(t.run) {
						run.SplitSectionParagraph, t.splitSectionParagraph = true, true
						targets[run.ID] = t
					}
				}
			}
		} else if allowed && p.parent == body && (out.PageBreakAfter || out.ColumnBreakAfter) {
			targets[out.ID] = target{node: p, paragraph: p, kind: "update_trailing_boundary"}
			if out.List == nil {
				layoutSplitRun = layoutEndingSplitRun(p, trailingBreak, root.source)
			}
		}
		if layoutSplitRun != nil {
			for index := range out.Runs {
				run := &out.Runs[index]
				if t := targets[run.ID]; t.run == layoutSplitRun && t.kind == "replace_run_text" {
					run.SplitLayoutParagraph, t.splitLayoutParagraph = true, true
					t.leadingSplitPageBreak, t.inheritedSplitPageBreak = out.PageBreakBefore, inheritedPageBreakBefore
					targets[run.ID] = t
				}
			}
		}
		return out
	}
	captionMoves := pictureCaptionMoveBounds(root)
	var captionRange map[*node]bool
	var captionBookmarks map[*node]bool
	var tableReferences map[*node]tableCaptionReference
	captionReady, captionRangesValid := false, false
	if body.has("tbl") {
		captionBookmarks = figureBookmarkMarkers(root)
		if captionBookmarks == nil {
			captionBookmarks = map[*node]bool{}
		}
		tableReferences = tableCaptionReferences(root, captionBookmarks)
		if !body.has("permStart") && !body.has("permEnd") {
			captionRange, captionRangesValid = bodyRangeBlocksExcept(body, captionBookmarks)
		}
		if captionRangesValid {
			_, err := documentTableCaptionFields(body)
			captionReady = err == nil
		}
	}

	var controlRanges map[*node]bool
	var controlRangesValid, controlRangesChecked bool
	canEditBlockControl := func(child *node) bool {
		if !controlRangesChecked {
			controlRanges, controlRangesValid = contentControlRanges(body)
			controlRangesChecked = true
		}
		return controlRangesValid && !controlRanges[child]
	}
	var tocBookmarks map[string]tocBookmarkRange
	for index, child := range body.children {
		tocCache := writerTOCCache(child)
		paginatedTOC := linkedPaginatedTOC(child)
		switch {
		case child.is("p"):
			p := paragraph(child, true, false, "replace_run_text", 0)
			if !protected[child] && p.StructureEditable && canEditBlockControl(child) {
				target := targets[p.ID]
				target.bodyControlInsertable = true
				targets[p.ID] = target
				p.RepeatInsertable, p.CheckboxInsertable = true, true
			}
			blocks = append(blocks, Block{ID: p.ID, Type: "paragraph", Paragraph: &p})
			bodyParagraphs[child] = &p
		case child.is("tbl"):
			block := Block{ID: id(), Type: "table", Rows: []Row{}}
			grid, simple := simpleTable(child)
			block.TableEditable = simple
			block.PrependParagraph = leadingBodyTable(child)
			if block.TableEditable {
				block.TableFigureOrderProtected = tableHasFigureCaptions(child)
				block.TableCaptionInsertable = captionReady && !captionRange[child] && !protected[child] &&
					!child.has("tblpPr") && tableCaptionBoundary(body.children, index)
				caption := tableReferences[child]
				block.TableCaptionReferenceProtected = caption.bookmark != nil
				if !captionRangesValid || captionRange[child] || protected[child] || child.has("tblpPr") ||
					caption.value != nil && (captionRange[caption.first.parent] || protected[caption.first.parent]) {
					caption = tableCaptionReference{}
				}
				block.TableCaptionReference = caption.label
				targets[block.ID] = target{node: child, kind: "update_table", tableCaptionInsertable: block.TableCaptionInsertable, tableCaptionReference: caption, tableCaptionReferenceProtected: block.TableCaptionReferenceProtected}
			} else if block.PrependParagraph {
				targets[block.ID] = target{node: child, kind: "leading_body_table"}
			}
			// Merged, nested or revision-marked tables are inspection-only.
			allowed := true
			for _, name := range []string{"gridSpan", "vMerge", "hMerge", "ins", "del", "sdt", "gridBefore", "gridAfter", "tblPrChange", "trPrChange", "tcPrChange"} {
				if child.has(name) {
					allowed = false
				}
			}
			for _, row := range child.children {
				if !row.is("tr") {
					if !row.is("tblPr") && !row.is("tblGrid") {
						allowed = false
					}
					continue
				}
				for _, cell := range row.children {
					if cell.is("tc") && cell.has("tbl") {
						allowed = false
					}
				}
			}
			if !allowed {
				unsupported = true
			}
			captionGrid := block.TableEditable
			if !captionGrid && len(captionBookmarks) != 0 {
				_, captionGrid = simpleTableExceptCaptionBookmarks(child, captionBookmarks)
			}
			cellCaptions := allowed && captionGrid && captionRangesValid && !captionRange[child] && !child.has("tblpPr")
			nativeCaptionMoves := allowed && captionMoves.allowsNativeTable(child)
			var chartWidths []int
			if allowed && simple && !protected[child] && child.has("drawing") {
				if !chartRangesChecked {
					chartRanges, chartRangesValid = bodyRangeBlocks(body)
					chartRangesValid = chartRangesValid && !body.has("permStart") && !body.has("permEnd")
					chartRangesChecked = true
				}
				if chartRangesValid && !chartRanges[child] {
					chartWidths = chartTableColumnWidths(child, grid)
				}
			}
			for _, row := range child.children {
				if !row.is("tr") {
					continue
				}
				heights := row.child("trPr")
				variableHeight := countChild(heights, "trHeight") <= 1 && heights.child("trHeight").attr("hRule") != "exact"
				allowCellCaption := cellCaptions && variableHeight
				r := Row{Cells: []Cell{}, Height: tableRowHeight(row)}
				for _, cell := range row.children {
					if !cell.is("tc") {
						continue
					}
					c := Cell{ID: id(), Paragraphs: []Paragraph{}}
					chartWidthLimit := 0
					if variableHeight && len(chartWidths) > len(r.Cells) {
						chartWidthLimit = chartWidths[len(r.Cells)]
					}
					for _, p := range cell.children {
						if p.is("p") {
							c.Paragraphs = append(c.Paragraphs, paragraph(p, allowed, allowCellCaption, "replace_cell_text", chartWidthLimit))
						} else if !p.is("tcPr") {
							unsupported = true
						}
					}
					if variableHeight && (allowCellCaption || nativeCaptionMoves) {
						captionMoves.markCell(cell, c.Paragraphs, protected, targets, root.source, styles, allowCellCaption)
					}
					r.Cells = append(r.Cells, c)
				}
				block.Rows = append(block.Rows, r)
			}
			blocks = append(blocks, block)
		case tocCache != nil || paginatedTOC != nil:
			var text string
			editable := canEditBlockControl(child) && !protected[child]
			if paginatedTOC == nil {
				text = textContent(tocCache)
			} else {
				text = paginatedTOC.text()
				if editable {
					if tocBookmarks == nil {
						index := readBookmarks(root)
						tocBookmarks = paginatedTOCBookmarks(body, &index, styles)
					}
					editable = paginatedTOC.canRefresh(tocBookmarks)
				}
			}
			object := &ObjectInfo{Kind: "toc", Text: reviewText(text, 1024), Editable: editable}
			block := Paragraph{ID: id(), Runs: []Run{{ID: id(), Text: object.Text, Object: object}}}
			if editable {
				targets[block.Runs[0].ID] = target{node: child, kind: "toc"}
			}
			blocks = append(blocks, Block{ID: block.ID, Type: "paragraph", Paragraph: &block})
		case isRepeatSection(child):
			object := projectRepeatSection(child, root.source, canEditBlockControl(child))
			block := Paragraph{ID: id(), Runs: []Run{{ID: id(), Text: strings.Join(object.RepeatSection.Items, "\n"), Object: object}}}
			if object.RepeatSection.Editable {
				targets[block.Runs[0].ID] = target{node: child, kind: "repeat_section"}
			} else {
				unsupported = true
			}
			blocks = append(blocks, Block{ID: block.ID, Type: "paragraph", Paragraph: &block})
		case child.is("sectPr"):
		default:
			unsupported = true
		}
		if counter > maxRuns {
			return nil, nil, false, fmt.Errorf("DOCX inspection structure limit exceeded")
		}
	}
	markSectionParagraphMerges(root, bodyParagraphs, targets)
	markTrackableParagraphBreaks(root, bodyParagraphs, targets)
	markParagraphBreakRevisions(root, bodyParagraphs, protected, targets)
	markBookmarkParagraphs(root, bodyParagraphs, protected, targets)
	markHyperlinkParagraphs(root, bodyParagraphs, protected, targets)
	markNoteParagraphs(root, bodyParagraphs, protected, targets)
	markCommentParagraphs(root, bodyParagraphs, protected, targets)
	captionMoves.markContainer(body, bodyParagraphs, protected, targets, root.source, styles, true)
	markDrawingMoves(root, bodyParagraphs, protected, targets, styles)
	markDisplayMathMoves(root, bodyParagraphs, protected, targets, styles)
	return blocks, targets, unsupported, nil
}
