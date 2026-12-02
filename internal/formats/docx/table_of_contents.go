package docx

import (
	"fmt"
	"strings"
)

const headingTOCInstruction = `TOC \o "1-3" \h \z \u`

func tocObjectKind(field *node) string {
	if !field.is("fldSimple") || len(field.children) != 1 || !field.children[0].is("r") {
		return ""
	}
	for _, child := range field.children[0].children {
		if !child.is("t") && !plainLineBreak(child) {
			return ""
		}
	}
	switch strings.ToUpper(strings.Join(strings.Fields(field.attr("instr")), " ")) {
	case strings.ToUpper(headingTOCInstruction):
		return "toc"
	case strings.ToUpper(figureListInstruction):
		return "figure_list"
	case strings.ToUpper(tableListInstruction):
		return "table_list"
	default:
		return ""
	}
}

func hasTableOfContents(body *node) bool {
	return anyWordField(body, func(_ *node, code string) bool {
		isTOC, label := tocInstructionLabel(code)
		return isTOC && label == ""
	})
}

func anyWordField(root *node, matches func(simple *node, code string) bool) bool {
	return visitWordFields(root, func(simple, _ *node, code string) bool {
		return matches(simple, code)
	})
}

func visitWordFields(root *node, matches func(simple, begin *node, code string) bool) bool {
	type complexInstruction struct {
		code      strings.Builder
		begin     *node
		separated bool
	}
	var fields []*complexInstruction
	var visit func(*node) bool
	visit = func(n *node) bool {
		switch {
		case n.is("fldSimple"):
			simple := n
			if len(fields) != 0 {
				simple = nil
			}
			if matches(simple, nil, n.attr("instr")) {
				return true
			}
		case n.is("fldChar"):
			switch n.attr("fldCharType") {
			case "begin":
				fields = append(fields, &complexInstruction{begin: n})
			case "separate", "end":
				if depth := len(fields); depth != 0 {
					field := fields[depth-1]
					begin := field.begin
					if depth != 1 {
						begin = nil
					}
					if !field.separated && matches(nil, begin, field.code.String()) {
						return true
					}
					field.separated = true
					if n.attr("fldCharType") == "end" {
						fields = fields[:depth-1]
					}
				}
			}
		case n.is("instrText") && len(fields) != 0:
			field := fields[len(fields)-1]
			if !field.separated {
				field.code.WriteString(n.text.String())
			}
		}
		for _, child := range n.children {
			if visit(child) {
				return true
			}
		}
		return false
	}
	return visit(root)
}

func (p *documentPackage) insertTableOfContents(paragraph *node) ([]replacement, error) {
	root := paragraph.parent.parent
	if hasTableOfContents(root.child("body")) {
		return nil, fmt.Errorf("DOCX document already contains a table of contents")
	}
	content, err := p.tocHeadingText(root)
	if err != nil {
		return nil, err
	}
	if content == "" {
		return nil, fmt.Errorf("DOCX table of contents requires heading text")
	}
	return insertTOCCache(paragraph, headingTOCInstruction, content), nil
}

func insertTOCCache(paragraph *node, instruction, content string) []replacement {
	// Cache the visible labels. The native field resolves page numbers and
	// internal links when the document editor updates its fields.
	raw := `<w:p xmlns:w="` + wordNS + `"><w:fldSimple w:dirty="true" w:instr="` + escapeText(instruction) +
		`"><w:r>` + inlineXML(content) + `</w:r></w:fldSimple></w:p>`
	return []replacement{{start: paragraph.start, end: paragraph.start, data: []byte(raw)}}
}
func (p *documentPackage) tocHeadingText(root *node) (string, error) {
	blocks, _, _, err := inspectDocument(root, "toc", 0, p.styles)
	if err != nil {
		return "", err
	}
	var headings []string
	for _, block := range blocks {
		item := block.Paragraph
		if item == nil || item.OutlineLevel == nil || *item.OutlineLevel < 0 || *item.OutlineLevel > 2 {
			continue
		}
		var heading strings.Builder
		for _, run := range item.Runs {
			heading.WriteString(run.Text)
		}
		text := strings.Join(strings.Fields(heading.String()), " ")
		if text != "" {
			headings = append(headings, strings.Repeat("  ", *item.OutlineLevel)+text)
		}
	}
	content := strings.Join(headings, "\n")
	if !validInlineText(content) {
		return "", fmt.Errorf("DOCX table of contents requires heading text within the plain text limit")
	}
	return content, nil
}

func tocCacheRun(field *node, data []byte) *node {
	if tocObjectKind(field) == "" || field.parent == nil || !field.parent.is("p") ||
		field.parent.parent == nil || !field.parent.parent.is("body") || len(field.parent.children) != 1 ||
		!onOff(field.attr("dirty"), false) || strings.Contains(string(data[field.start:field.end]), "<!--") {
		return nil
	}
	for _, attr := range field.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "instr" && attr.Name.Local != "dirty") {
			return nil
		}
	}
	run := field.children[0]
	if !onlyNamespaceAttributes(run) || strings.TrimSpace(run.text.String()) != "" {
		return nil
	}
	for _, child := range run.children {
		if child.is("t") && !plainTextAttributes(child) {
			return nil
		}
	}
	return run
}

func isTOCGallery(control *node) bool {
	return control.is("sdt") &&
		control.child("sdtPr").child("docPartObj").child("docPartGallery").attr("val") == "Table of Contents"
}

// Writer serializes an unpaginated Foloom index as one cache run inside
// a native document-part control. Real entry paragraphs, links and page
// fields require separate handling and must stay opaque to this edit.
func writerTOCCache(control *node) *node {
	if !isTOCGallery(control) || !control.parent.is("body") || !control.parent.parent.is("document") || len(control.children) != 2 {
		return nil
	}
	data := control.parent.parent.source
	if strings.Contains(string(data[control.start:control.end]), "<!--") {
		return nil
	}
	properties, contents := control.children[0], control.children[1]
	if !properties.is("sdtPr") || len(properties.children) != 1 ||
		!contents.is("sdtContent") || len(contents.children) != 1 {
		return nil
	}
	paragraph := contents.children[0]
	if !paragraph.is("p") || strings.TrimSpace(paragraph.text.String()) != "" ||
		paragraph.has("pPrChange") || paragraph.has("rPrChange") {
		return nil
	}
	runs := paragraph.children
	if len(runs) > 0 && runs[0].is("pPr") {
		runs = runs[1:]
	}
	if len(runs) != 5 {
		return nil
	}
	for index, role := range []string{"begin", "separate", "end"} {
		if !tocFieldMarker(runs[index*2], role) {
			return nil
		}
	}
	instruction := singleFieldRun(runs[1], "instrText")
	if instruction == nil || !plainTextAttributes(instruction) {
		return nil
	}
	switch strings.ToUpper(strings.Join(strings.Fields(instruction.text.String()), " ")) {
	case strings.ToUpper(headingTOCInstruction), `TOC \Z \O "1-3" \U \H`:
	default:
		return nil
	}
	cache := runs[3]
	if !cache.is("r") || !onlyNamespaceAttributes(cache) || strings.TrimSpace(cache.text.String()) != "" {
		return nil
	}
	payload := cache.children
	if len(payload) > 0 && payload[0].is("rPr") {
		if textContent(payload[0]) != "" {
			return nil
		}
		payload = payload[1:]
	}
	if len(payload) == 0 {
		return nil
	}
	for _, item := range payload {
		if !plainLineBreak(item) && !(item.is("t") && len(item.children) == 0 && plainTextAttributes(item)) {
			return nil
		}
	}
	return cache
}

func (p *documentPackage) updateTableOfContents(t target, bookmarks *bookmarkIndex) ([]replacement, error) {
	if t.kind != "toc" {
		return nil, fmt.Errorf("protected DOCX table of contents")
	}
	run := tocCacheRun(t.node, p.document)
	var root *node
	if isTOCGallery(t.node) {
		if toc := linkedPaginatedTOC(t.node); toc != nil {
			return toc.updates(paginatedTOCBookmarks(t.node.parent, bookmarks, p.styles))
		}
		run = writerTOCCache(t.node)
		root = t.node.parent.parent
	} else {
		root = t.paragraph.parent.parent
	}
	if run == nil {
		return nil, fmt.Errorf("protected DOCX table of contents")
	}
	content, err := p.tocHeadingText(root)
	if err != nil {
		return nil, err
	}
	return replaceTOCCache(run, content), nil
}

func replaceTOCCache(run *node, content string) []replacement {
	if content == textContent(run) {
		return nil
	}
	start := run.inner
	if properties := run.child("rPr"); properties != nil {
		start = properties.end
	}
	return []replacement{{start: start, end: run.endStart, data: []byte(inlineXML(content))}}
}
