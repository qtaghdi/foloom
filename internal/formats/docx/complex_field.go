package docx

import (
	"bytes"
	"slices"
	"strings"
)

type complexFieldResult struct {
	run, text   *node
	codes, runs []*node
	instruction string
}

func fieldResultParagraph(paragraph *node) bool {
	return paragraph.parent.is("body") && plainComplexFieldParagraph(paragraph)
}

func plainComplexFieldParagraph(paragraph *node) bool {
	if !paragraph.is("p") {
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
	if !paragraph.parent.is("body") {
		return nil
	}
	return localComplexFieldResult(paragraph, data)
}

func localComplexFieldResult(paragraph *node, data []byte) *complexFieldResult {
	if len(paragraph.children) < 5 || !paragraph.has("fldChar") || !plainComplexFieldParagraph(paragraph) ||
		paragraph.has("fldSimple") {
		return nil
	}
	// Keep one direct field in one body paragraph. Between the begin marker
	// and separator Word can partition the instruction across several runs.
	var positions []int
	for index, run := range paragraph.children {
		if run.has("fldChar") {
			positions = append(positions, index)
		}
	}
	if len(positions) != 3 {
		return nil
	}
	begin, separate, end := positions[0], positions[1], positions[2]
	if separate-begin < 2 || separate-begin > 17 || end != separate+2 {
		return nil
	}
	for index, kind := range []string{"begin", "separate", "end"} {
		marker := singleFieldRun(paragraph.children[positions[index]], "fldChar")
		if marker == nil || marker.attr("fldCharType") != kind || strings.TrimSpace(marker.text.String()) != "" {
			return nil
		}
		for _, attr := range marker.attrs {
			if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "fldCharType" &&
				!(attr.Name.Local == "dirty" && kind == "begin")) {
				return nil
			}
		}
	}
	var instruction strings.Builder
	var codes []*node
	for _, run := range paragraph.children[begin+1 : separate] {
		code := singleFieldRun(run, "instrText")
		if code == nil || !plainTextAttributes(code) || instruction.Len()+code.text.Len() > 1024 {
			return nil
		}
		codes = append(codes, code)
		instruction.WriteString(code.text.String())
	}
	run := paragraph.children[separate+1]
	result := singleFieldRun(run, "t")
	if result == nil || !plainTextAttributes(result) ||
		strings.Contains(string(data[paragraph.children[begin].start:paragraph.children[end].end]), "<!--") {
		return nil
	}
	return &complexFieldResult{run: run, text: result, codes: codes, runs: paragraph.children[begin : end+1], instruction: instruction.String()}
}

// The existing field validator identifies the exact group. Only separately
// stored plain neighboring text can be edited, without structural operations.
func hasSeparateReferenceText(p *node, field *complexFieldResult, data []byte) bool {
	if !p.parent.is("body") || p.has("sectPr") || bytes.Contains(data[p.start:p.end], []byte("<!--")) {
		return false
	}
	foundText := false
	for _, run := range p.children {
		if run == p.child("pPr") || slices.Contains(field.runs, run) {
			continue
		}
		text := singleFieldRun(run, "t")
		if text == nil || !plainTextAttributes(text) {
			return false
		}
		foundText = true
	}
	return foundText
}
