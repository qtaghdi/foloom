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
	return plainBookmarkRangeText(start, end)
}

func isBodyPointBookmark(index *bookmarkIndex, start *node) bool {
	if !index.safeStart(start) || !start.parent.is("p") || !start.parent.parent.is("body") {
		return false
	}
	end := index.ends[start.attr("id")][0]
	if end.parent != start.parent || len(start.children) != 0 || len(end.children) != 0 ||
		strings.TrimSpace(start.text.String()) != "" || strings.TrimSpace(end.text.String()) != "" {
		return false
	}
	siblings := start.parent.children
	next := sort.Search(len(siblings), func(i int) bool { return siblings[i].start > start.start })
	return next < len(siblings) && siblings[next] == end
}

func plainBookmarkRangeText(start, end *node) string {
	runs := start.parent.children
	first := sort.Search(len(runs), func(i int) bool { return runs[i].start > start.start })
	last := sort.Search(len(runs), func(i int) bool { return runs[i].start >= end.start })
	_, text := plainTextRunNodes(runs[first:last])
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return text
}

func bookmarkFieldTarget(field *node) (kind, bookmark string, linked bool) {
	if !field.is("fldSimple") || len(field.children) != 1 || strings.TrimSpace(field.text.String()) != "" {
		return "", "", false
	}
	for _, attr := range field.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "instr" && attr.Name.Local != "dirty") {
			return "", "", false
		}
	}
	nodes, _ := plainTextRunNodes(field.children)
	if len(nodes) != 1 {
		return "", "", false
	}
	return bookmarkFieldInstruction(field.attr("instr"))
}

func bookmarkFieldInstruction(raw string) (kind, bookmark string, linked bool) {
	instruction := strings.Fields(raw)
	if len(instruction) < 2 || !validBookmarkTarget(instruction[1]) {
		return "", "", false
	}
	kind = strings.ToUpper(instruction[0])
	if kind != "REF" && kind != "PAGEREF" {
		return "", "", false
	}
	number, merge := false, false
	for index := 2; index < len(instruction); index++ {
		switch {
		case !linked && strings.EqualFold(instruction[index], `\h`):
			linked = true
		case !number && kind == "REF" && strings.EqualFold(instruction[index], `\n`):
			number = true
		case !merge && instruction[index] == `\*` && index+1 < len(instruction) &&
			strings.EqualFold(instruction[index+1], "MERGEFORMAT"):
			merge = true
			index++
		default:
			return "", "", false
		}
	}
	if number {
		kind = "number"
	}
	return kind, instruction[1], linked
}

func bookmarkFieldXML(index *bookmarkIndex, name, action, number string) (string, error) {
	if !validBookmarkTarget(name) || index.names[strings.ToLower(name)] != 1 {
		return "", fmt.Errorf("invalid or ambiguous DOCX bookmark")
	}
	for _, starts := range index.starts {
		if len(starts) != 1 || starts[0].attr("name") != name {
			continue
		}
		text := bookmarkedPlainText(index, starts[0])
		if text == "" && (action != "insert_bookmark_page_ref" || !isBodyPointBookmark(index, starts[0])) {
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
		return renameComplexBookmarkOperand(data, field, newName)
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

// Replace only the bookmark token, even if Word split the token between
// instruction runs. Other text, spacing, switches, and run wrappers stay raw.
func renameComplexBookmarkOperand(data []byte, field *complexFieldResult, newName string) ([]replacement, error) {
	raw := field.instruction
	first := strings.TrimLeftFunc(raw, unicode.IsSpace)
	commandEnd := strings.IndexFunc(first, unicode.IsSpace)
	if commandEnd < 0 {
		return nil, fmt.Errorf("missing DOCX bookmark field operand")
	}
	operand := strings.TrimLeftFunc(first[commandEnd:], unicode.IsSpace)
	words := strings.Fields(operand)
	if len(words) == 0 {
		return nil, fmt.Errorf("missing DOCX bookmark field operand")
	}
	begin := len(raw) - len(operand)
	end := begin + len(words[0])
	var edits []replacement
	offset := 0
	for _, code := range field.codes {
		value := code.text.String()
		if string(data[code.inner:code.endStart]) != value {
			return nil, fmt.Errorf("protected DOCX bookmark field code")
		}
		left := max(begin, offset)
		right := min(end, offset+len(value))
		if left < right {
			var span []byte
			if left == begin {
				span = []byte(newName)
			}
			edits = append(edits, replacement{start: code.inner + left - offset, end: code.inner + right - offset, data: span})
		}
		offset += len(value)
	}
	return edits, nil
}
