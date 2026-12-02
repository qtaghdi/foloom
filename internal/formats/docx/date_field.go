package docx

import (
	"fmt"
	"strings"
	"time"
	"unicode"
)

const (
	defaultWordDateFormat = "yyyy-MM-dd"
	dateFieldLayout       = time.DateOnly
)

var wordNumericDateLayouts = map[string]string{
	defaultWordDateFormat: dateFieldLayout,
	"yyyy.MM.dd":          "2006.01.02",
	"MM/dd/yyyy":          "01/02/2006",
}

func dateFieldDisplayLayout(field *node) string {
	if !field.is("fldSimple") {
		return ""
	}
	return numericDateInstruction(field.attr("instr"))
}

func numericDateInstruction(instruction string) string {
	instruction = strings.TrimSpace(instruction)
	end := strings.IndexFunc(instruction, unicode.IsSpace)
	if end == -1 || !strings.EqualFold(instruction[:end], "DATE") {
		return ""
	}
	format, ok := strings.CutPrefix(strings.TrimSpace(instruction[end:]), `\@`)
	format = strings.TrimSpace(format)
	if !ok || len(format) < 2 || format[0] != '"' || format[len(format)-1] != '"' {
		return ""
	}
	// Writer exports the literal punctuation with a backslash inside the
	// quoted switch. Accept just the same exact numeric display formats.
	format = dateFieldPunctuation.Replace(format[1 : len(format)-1])
	return wordNumericDateLayouts[format]
}

var dateFieldPunctuation = strings.NewReplacer(`\.`, ".", `\/`, "/", `\-`, "-")

func dateFieldXML(now time.Time, format string) (string, error) {
	if format == "" {
		format = defaultWordDateFormat
	}
	layout := wordNumericDateLayouts[format]
	if layout == "" {
		return "", fmt.Errorf("unsupported DOCX date field format")
	}
	instruction := `DATE \@ "` + format + `"`
	return `<w:fldSimple xmlns:w="` + wordNS + `" w:instr="` + escapeText(instruction) + `"><w:r><w:t>` +
		now.UTC().Format(layout) + `</w:t></w:r></w:fldSimple>`, nil
}

func dateFieldParagraph(paragraph *node) bool {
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

func dateFieldCache(field *node, data []byte) *node {
	layout := dateFieldDisplayLayout(field)
	if layout == "" || field.parent == nil || !dateFieldParagraph(field.parent) ||
		field.parent.has("fldChar") || field.parent.has("instrText") || len(field.children) != 1 {
		return nil
	}
	for _, attr := range field.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "instr" && attr.Name.Local != "dirty") {
			return nil
		}
	}
	return numericDateCache(singleDateFieldRun(field.children[0], "t"), layout, data)
}

func singleDateFieldRun(run *node, kind string) *node {
	if !run.is("r") || strings.TrimSpace(run.text.String()) != "" ||
		len(run.children) != 1 && !(len(run.children) == 2 && run.children[0].is("rPr")) {
		return nil
	}
	node := run.children[len(run.children)-1]
	if node.is(kind) && len(node.children) == 0 {
		return node
	}
	return nil
}

func numericDateCache(cache *node, layout string, data []byte) *node {
	if cache == nil || !plainTextAttributes(cache) {
		return nil
	}
	// Replace only canonical numeric text, preserving markup and run properties.
	value := cache.text.String()
	if len(value) != len(layout) || string(data[cache.inner:cache.endStart]) != value {
		return nil
	}
	date, err := time.Parse(layout, value)
	if err != nil || date.Year() < 1 || date.Format(layout) != value {
		return nil
	}
	return cache
}

type complexDateCache struct {
	run    *node
	result *node
	layout string
}

func findComplexDateCache(paragraph *node, data []byte) *complexDateCache {
	if len(paragraph.children) < 5 || !paragraph.has("fldChar") || !dateFieldParagraph(paragraph) ||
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
		marker := singleDateFieldRun(item.run, "fldChar")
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
	instruction := singleDateFieldRun(runs[1], "instrText")
	if instruction == nil || !plainTextAttributes(instruction) {
		return nil
	}
	layout := numericDateInstruction(instruction.text.String())
	if layout == "" {
		return nil
	}
	cache := numericDateCache(singleDateFieldRun(runs[3], "t"), layout, data)
	if cache == nil {
		return nil
	}
	return &complexDateCache{run: runs[3], result: cache, layout: layout}
}

func refreshDateField(data []byte, target target, now time.Time) ([]replacement, error) {
	if target.kind != "date_field" {
		return nil, fmt.Errorf("protected DOCX date field")
	}
	var cache *node
	var layout string
	if field := target.complexDate; field != nil {
		cache, layout = field.result, field.layout
	} else {
		cache, layout = dateFieldCache(target.node, data), dateFieldDisplayLayout(target.node)
	}
	if cache == nil {
		return nil, fmt.Errorf("protected DOCX date field")
	}
	value := now.UTC().Format(layout)
	if value == cache.text.String() {
		return nil, nil
	}
	return []replacement{{start: cache.inner, end: cache.endStart, data: []byte(value)}}, nil
}
