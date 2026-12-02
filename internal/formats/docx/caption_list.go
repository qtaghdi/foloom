package docx

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const (
	figureListInstruction = `TOC \c "Figure" \h \z`
	tableListInstruction  = `TOC \c "Table" \h \z`
)

var wordFieldTokens = regexp.MustCompile(`"[^"]*"|[^\s"]+`)

func tocInstructionLabel(code string) (bool, string) {
	if words := strings.Fields(code); len(words) == 0 || !strings.EqualFold(words[0], "TOC") {
		return false, ""
	}
	// Keep quoted switch arguments intact so a backslash inside an argument
	// does not turn a heading table of contents into a caption list.
	tokens := wordFieldTokens.FindAllString(code, -1)
	for i, token := range tokens[:len(tokens)-1] {
		if strings.EqualFold(token, `\c`) {
			return true, strings.Trim(tokens[i+1], `"`)
		}
	}
	return true, ""
}

func insertCaptionList(paragraph *node, sequence, instruction string) ([]replacement, error) {
	body := paragraph.parent
	if anyWordField(body, func(_ *node, code string) bool {
		isTOC, label := tocInstructionLabel(code)
		return isTOC && strings.EqualFold(label, sequence)
	}) {
		return nil, fmt.Errorf("DOCX document already contains a %s caption list", sequence)
	}
	content, err := captionListText(body, sequence)
	if err != nil {
		return nil, err
	}
	if content == "" {
		return nil, fmt.Errorf("DOCX caption list requires a %s caption", sequence)
	}
	return insertTOCCache(paragraph, instruction, content), nil
}

func isCaptionSequence(code, label string) bool {
	words := strings.Fields(code)
	return len(words) >= 2 && strings.EqualFold(words[0], "SEQ") && strings.EqualFold(strings.Trim(words[1], `"`), label)
}

func captionListText(body *node, sequence string) (string, error) {
	var lines strings.Builder
	var listError error
	var cellRanges map[*node]bool
	var captionMarkers map[*node]bool
	cellTables := map[*node]bool{}
	protected := fmt.Errorf("protected DOCX %s caption sequence", sequence)
	visitWordFields(body, func(field, begin *node, code string) bool {
		if !isCaptionSequence(code, sequence) {
			return false
		}
		var paragraph *node
		var complex *complexFieldResult
		if field != nil {
			paragraph = field.parent
		} else if begin != nil && begin.parent.is("r") && begin.parent.parent.is("p") {
			paragraph = begin.parent.parent
			complex = localComplexFieldResult(paragraph, body.parent.source)
			if complex == nil || complex.runs[0] != begin.parent {
				listError = protected
				return true
			}
		}
		if !paragraph.is("p") {
			listError = protected
			return true
		}
		if paragraph.parent != body {
			if sequence != "Figure" || pictureCaptionBody(paragraph) != body {
				listError = protected
				return true
			}
			if cellRanges == nil {
				var valid bool
				captionMarkers = figureBookmarkMarkers(body.parent)
				if captionMarkers == nil {
					captionMarkers = map[*node]bool{}
				}
				index := readBookmarks(body.parent)
				markers, _ := projectedCellFigureBookmarks(&index, body.parent.source)
				for marker := range markers {
					captionMarkers[marker] = true
				}
				cellRanges, valid = bodyRangeBlocksExcept(body, captionMarkers)
				if !valid || body.has("permStart") || body.has("permEnd") {
					listError = protected
					return true
				}
			}
			table := paragraph.parent.parent.parent
			if _, checked := cellTables[table]; !checked {
				_, simple := simpleTableExceptCaptionBookmarks(table, captionMarkers)
				cellTables[table] = simple && !cellRanges[table] && !table.has("tblpPr")
			}
			caption := readFigureCaption(paragraph, body.parent.source)
			if !cellTables[table] || field != nil && (caption.number == nil || caption.number.parent.parent != field ||
				caption.bookmark != nil && !captionMarkers[caption.bookmark]) {
				listError = protected
				return true
			}
		}
		var label string
		var err error
		if complex != nil {
			label, err = complexCaptionLabel(paragraph, complex)
		} else {
			label, err = captionLabel(paragraph, field)
		}
		if err != nil {
			listError = err
			return true
		}
		if lines.Len() != 0 {
			lines.WriteByte('\n')
		}
		lines.WriteString(label)
		if lines.Len() > maxTextBytes {
			listError = fmt.Errorf("DOCX caption list exceeds the text size limit")
			return true
		}
		return false
	})
	if listError != nil {
		return "", listError
	}
	content := lines.String()
	if !validInlineText(content) {
		return "", fmt.Errorf("DOCX caption list exceeds the plain text limit")
	}
	return content, nil
}

func captionLabel(paragraph, field *node) (string, error) {
	protected := fmt.Errorf("protected DOCX caption paragraph")
	if !ordinaryCaptionCode(field.attr("instr")) {
		return "", protected
	}
	for _, attr := range field.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "instr" && attr.Name.Local != "dirty") {
			return "", protected
		}
	}
	texts, result := plainTextRunNodes(field.children)
	number, err := strconv.ParseInt(result, 10, 32)
	if len(texts) != 1 || err != nil || number < 1 {
		return "", protected
	}
	return captionParagraphLabel(paragraph, field, field, result)
}

func ordinaryCaptionCode(code string) bool {
	words := strings.Fields(code)
	return len(words) == 2 || len(words) == 4 && words[2] == `\*` && strings.EqualFold(words[3], "ARABIC")
}

func complexCaptionLabel(paragraph *node, field *complexFieldResult) (string, error) {
	result := field.text.text.String()
	number, err := strconv.ParseInt(result, 10, 32)
	if !ordinaryCaptionCode(field.instruction) || err != nil || number < 1 {
		return "", fmt.Errorf("protected DOCX caption paragraph")
	}
	return captionParagraphLabel(paragraph, field.runs[0], field.runs[len(field.runs)-1], result)
}

func captionParagraphLabel(paragraph, from, to *node, result string) (string, error) {
	protected := fmt.Errorf("protected DOCX caption paragraph")
	var label strings.Builder
	for _, child := range paragraph.children {
		switch {
		case child == from:
			label.WriteString(result)
		case child.start > from.start && child.end <= to.end:
		case child.is("pPr"):
			if child.has("sectPr") || child.has("pPrChange") {
				return "", protected
			}
		case child.is("bookmarkStart"), child.is("bookmarkEnd"):
			// Word may add hidden bookmarks to link a caption after updating its list.
		default:
			nodes, value := plainTextRunNodes([]*node{child})
			if nodes == nil && (!child.is("r") || len(child.children) != 0) {
				return "", protected
			}
			label.WriteString(value)
		}
	}
	return strings.Join(strings.Fields(label.String()), " "), nil
}

func (p *documentPackage) updateCaptionList(t target) ([]replacement, error) {
	var sequence string
	switch t.kind {
	case "figure_list":
		sequence = "Figure"
	case "table_list":
		sequence = "Table"
	default:
		return nil, fmt.Errorf("protected DOCX caption list")
	}
	run := tocCacheRun(t.node, p.document)
	native := writerCaptionList(t.node, p.document)
	if run == nil && (native == nil || native.kind != t.kind) {
		return nil, fmt.Errorf("protected DOCX caption list")
	}
	content, err := captionListText(t.paragraph.parent, sequence)
	if err != nil {
		return nil, err
	}
	if native != nil {
		return native.replace(p.document, content), nil
	}
	return replaceTOCCache(run, content), nil
}
