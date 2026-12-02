package docx

import "strings"

type complexFieldResult struct {
	run, text, code *node
	runs            []*node
	instruction     string
}

func fieldResultParagraph(paragraph *node) bool {
	if !paragraph.is("p") || paragraph.parent == nil || !paragraph.parent.is("body") {
		return false
	}
	for _, name := range []string{"delInstrText", "ins", "del", "moveFrom", "moveTo", "pPrChange", "rPrChange"} {
		if paragraph.has(name) {
			return false
		}
	}
	return true
}

func singleFieldRun(run *node, kind string) *node {
	if !run.is("r") || strings.TrimSpace(run.text.String()) != "" ||
		len(run.children) != 1 && !(len(run.children) == 2 && run.children[0].is("rPr")) {
		return nil
	}
	if properties := run.child("rPr"); properties != nil {
		for _, marker := range []string{"fldChar", "instrText", "bookmarkStart", "bookmarkEnd", "hyperlink"} {
			if properties.has(marker) {
				return nil
			}
		}
	}
	node := run.children[len(run.children)-1]
	if node.is(kind) && len(node.children) == 0 {
		return node
	}
	return nil
}

func findComplexFieldResult(paragraph *node, data []byte) *complexFieldResult {
	if len(paragraph.children) < 5 || !paragraph.has("fldChar") || !fieldResultParagraph(paragraph) ||
		paragraph.has("fldSimple") {
		return nil
	}
	// A single field in one body paragraph with direct, separate runs is the
	// form emitted by Writer. Layout/tracking envelopes and nested fields
	// continue to use the generic protected-field path.
	first, count := -1, 0
	for index, run := range paragraph.children {
		if run.has("fldChar") {
			count++
			if first == -1 {
				first = index
			}
		}
	}
	if count != 3 || first+5 > len(paragraph.children) {
		return nil
	}
	runs := paragraph.children[first : first+5]
	markers := []struct {
		run  *node
		kind string
	}{{runs[0], "begin"}, {runs[2], "separate"}, {runs[4], "end"}}
	for _, item := range markers {
		marker := singleFieldRun(item.run, "fldChar")
		if marker == nil || marker.attr("fldCharType") != item.kind || strings.TrimSpace(marker.text.String()) != "" {
			return nil
		}
		for _, attr := range marker.attrs {
			if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "fldCharType" &&
				!(attr.Name.Local == "dirty" && item.kind == "begin")) {
				return nil
			}
		}
	}
	instruction := singleFieldRun(runs[1], "instrText")
	if instruction == nil || !plainTextAttributes(instruction) {
		return nil
	}
	result := singleFieldRun(runs[3], "t")
	if result == nil || !plainTextAttributes(result) ||
		strings.Contains(string(data[runs[0].start:runs[4].end]), "<!--") {
		return nil
	}
	return &complexFieldResult{run: runs[3], text: result, code: instruction, runs: runs, instruction: instruction.text.String()}
}
