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

func dateFieldCache(field *node, data []byte) *node {
	layout := dateFieldDisplayLayout(field)
	if layout == "" || field.parent == nil || !fieldResultParagraph(field.parent) ||
		field.parent.has("fldChar") || field.parent.has("instrText") || len(field.children) != 1 {
		return nil
	}
	for _, attr := range field.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "instr" && attr.Name.Local != "dirty") {
			return nil
		}
	}
	return numericDateCache(singleFieldRun(field.children[0], "t"), layout, data)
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

func findComplexDateCache(field *complexFieldResult, data []byte) *complexDateCache {
	if field == nil {
		return nil
	}
	layout := numericDateInstruction(field.instruction)
	if layout == "" {
		return nil
	}
	cache := numericDateCache(field.text, layout, data)
	if cache == nil {
		return nil
	}
	return &complexDateCache{run: field.run, result: cache, layout: layout}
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
