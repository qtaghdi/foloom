package docx

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

func bookmarkedPlainText(index *bookmarkIndex, start *node) string {
	if !index.safeStart(start) || !start.parent.is("p") || !start.parent.parent.is("body") {
		return ""
	}
	end := index.ends[start.attr("id")][0]
	// The write plan and bookmark index may come from separate XML parses.
	if end.parent == nil || end.parent.start != start.parent.start {
		return ""
	}
	runs := start.parent.children
	first := sort.Search(len(runs), func(i int) bool { return runs[i].start > start.start })
	last := sort.Search(len(runs), func(i int) bool { return runs[i].start >= end.start })
	_, text := plainTextRunNodes(runs[first:last])
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return text
}

func bookmarkFieldTarget(field *node) (kind, bookmark string) {
	if !field.is("fldSimple") || len(field.children) != 1 || strings.TrimSpace(field.text.String()) != "" {
		return "", ""
	}
	for _, attr := range field.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "instr" && attr.Name.Local != "dirty") {
			return "", ""
		}
	}
	nodes, _ := plainTextRunNodes(field.children)
	if len(nodes) != 1 {
		return "", ""
	}
	return bookmarkFieldInstruction(field.attr("instr"))
}

func bookmarkFieldInstruction(raw string) (kind, bookmark string) {
	instruction := strings.Fields(raw)
	if len(instruction) < 3 || !bookmarkName.MatchString(instruction[1]) {
		return "", ""
	}
	kind = strings.ToUpper(instruction[0])
	if kind == "REF" && len(instruction) == 4 &&
		((strings.EqualFold(instruction[2], `\n`) && strings.EqualFold(instruction[3], `\h`)) ||
			(strings.EqualFold(instruction[2], `\h`) && strings.EqualFold(instruction[3], `\n`))) {
		kind = "number"
	} else if len(instruction) != 3 || (kind != "REF" && kind != "PAGEREF") ||
		!strings.EqualFold(instruction[2], `\h`) {
		return "", ""
	}
	return kind, instruction[1]
}

func bookmarkFieldXML(index *bookmarkIndex, name, action, number string) (string, error) {
	if !bookmarkName.MatchString(name) || index.names[strings.ToLower(name)] != 1 {
		return "", fmt.Errorf("invalid or ambiguous DOCX bookmark")
	}
	for _, starts := range index.starts {
		if len(starts) != 1 || starts[0].attr("name") != name {
			continue
		}
		text := bookmarkedPlainText(index, starts[0])
		if text == "" {
			break
		}
		instruction := "REF " + name + ` \h`
		switch action {
		case "insert_bookmark_page_ref":
			instruction, text = "PAGEREF "+name+` \h`, "?"
		case "insert_bookmark_number_ref":
			if number == "" {
				return "", fmt.Errorf("DOCX bookmark requires a supported top-level number")
			}
			instruction, text = "REF "+name+` \n \h`, number
		}
		return `<dwr:fldSimple xmlns:dwr="` + wordNS + `" dwr:instr="` + instruction + `" dwr:dirty="true"><dwr:r>` +
			inlineXML(text) + `</dwr:r></dwr:fldSimple>`, nil
	}
	return "", fmt.Errorf("DOCX bookmark requires a plain text range")
}

func patchBookmarkField(data []byte, field *node, deleting bool, newName, display string) (replacement, error) {
	if !field.parent.is("p") || !field.parent.parent.is("body") ||
		strings.Contains(string(data[field.start:field.end]), "<!--") {
		return replacement{}, fmt.Errorf("protected DOCX bookmark field")
	}
	if deleting {
		run := field.children[0]
		open, close := scopedOpening(run, data, false)
		content := string(data[run.inner:run.endStart])
		text := run.child("t")
		if display != "" && text.text.String() != display {
			edit, err := replaceTextNode(data, text, display)
			if err != nil {
				return replacement{}, err
			}
			content = string(data[run.inner:edit.start]) + string(edit.data) + string(data[edit.end:run.endStart])
		}
		return replacement{start: field.start, end: field.end, data: []byte(open + content + close)}, nil
	}
	instruction := strings.Fields(field.attr("instr"))
	instruction[1] = newName
	open, _ := scopedOpening(field, data, false)
	open, err := patchOpeningAttributes(open, wordNS, map[string]string{"instr": strings.Join(instruction, " ")}, nil)
	if err != nil {
		return replacement{}, err
	}
	return replacement{start: field.start, end: field.inner, data: []byte(open)}, nil
}

func canRefreshBookmarkReference(field *node, data []byte) bool {
	paragraph := field.parent
	if !paragraph.is("p") || !paragraph.parent.is("body") ||
		strings.Contains(string(data[field.start:field.end]), "<!--") {
		return false
	}
	for _, name := range []string{"fldChar", "instrText", "delInstrText", "ins", "del", "moveFrom", "moveTo", "pPrChange", "rPrChange"} {
		if paragraph.has(name) {
			return false
		}
	}
	return true
}

func refreshBookmarkReference(data []byte, t target, bookmarks *bookmarkIndex) ([]replacement, error) {
	if !t.refreshableBookmarkRef {
		return nil, fmt.Errorf("protected DOCX bookmark field")
	}
	start := bookmarks.bodyBookmark(t.text)
	if start == nil {
		return nil, fmt.Errorf("DOCX bookmark field target does not exist")
	}
	value := displayedBookmarkText(bookmarks, start, data)
	if value == "" {
		return nil, fmt.Errorf("DOCX bookmark field requires a plain text range")
	}
	cache := t.bookmarkResult
	if cache == nil {
		cache = t.node.children[0].child("t")
	}
	if cache.text.String() == value {
		return nil, nil
	}
	edit, err := replaceTextNode(data, cache, value)
	if err != nil {
		return nil, err
	}
	return []replacement{edit}, nil
}

func patchComplexBookmarkField(data []byte, field *complexFieldResult, deleting bool, newName, display string) ([]replacement, error) {
	if !deleting {
		raw := field.instruction
		if string(data[field.code.inner:field.code.endStart]) != raw {
			return nil, fmt.Errorf("protected DOCX bookmark field code")
		}
		code := strings.TrimLeftFunc(raw, unicode.IsSpace)
		commandEnd := strings.IndexFunc(code, unicode.IsSpace)
		operand := strings.TrimLeftFunc(code[commandEnd:], unicode.IsSpace)
		name := strings.Fields(operand)[0]
		start := field.code.inner + len(raw) - len(operand)
		return []replacement{{start: start, end: start + len(name), data: []byte(newName)}}, nil
	}
	edits := make([]replacement, 0, len(field.runs))
	for _, run := range field.runs {
		if run == field.run {
			continue
		}
		for _, attr := range run.attrs {
			if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || !strings.HasPrefix(attr.Name.Local, "rsid")) {
				return nil, fmt.Errorf("protected DOCX bookmark field run")
			}
		}
		if props := run.child("rPr"); props != nil && (len(props.children) > 0 || strings.TrimSpace(props.text.String()) != "") {
			return nil, fmt.Errorf("protected DOCX bookmark field marker formatting")
		}
		edits = append(edits, replacement{start: run.start, end: run.end})
	}
	if display != "" && field.text.text.String() != display {
		updated, err := replaceTextNode(data, field.text, display)
		if err != nil {
			return nil, err
		}
		edits = append(edits, updated)
	}
	return edits, nil
}
