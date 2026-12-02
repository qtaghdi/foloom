package docx

import (
	"fmt"
	"strings"
	"time"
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
	parts := strings.Fields(field.attr("instr"))
	if len(parts) != 3 || !strings.EqualFold(parts[0], "DATE") || parts[1] != `\@` ||
		len(parts[2]) < 2 || parts[2][0] != '"' || parts[2][len(parts[2])-1] != '"' {
		return ""
	}
	return wordNumericDateLayouts[parts[2][1:len(parts[2])-1]]
}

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
	if layout == "" || field.parent == nil || !field.parent.is("p") ||
		field.parent.parent == nil || !field.parent.parent.is("body") || len(field.children) != 1 {
		return nil
	}
	for _, name := range []string{"fldChar", "instrText", "delInstrText", "ins", "del", "moveFrom", "moveTo", "pPrChange", "rPrChange"} {
		if field.parent.has(name) {
			return nil
		}
	}
	for _, attr := range field.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "instr" && attr.Name.Local != "dirty") {
			return nil
		}
	}
	run := field.children[0]
	cache := run.child("t")
	if !run.is("r") || cache == nil || len(cache.children) != 0 || !plainTextAttributes(cache) ||
		len(run.children) != 1 && !(len(run.children) == 2 && run.children[0].is("rPr")) {
		return nil
	}
	// Replace just the canonical numeric text so container formatting and XML
	// comments outside the date are preserved.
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

func refreshDateField(data []byte, target target, now time.Time) ([]replacement, error) {
	if target.kind != "date_field" {
		return nil, fmt.Errorf("protected DOCX date field")
	}
	cache := dateFieldCache(target.node, data)
	if cache == nil {
		return nil, fmt.Errorf("protected DOCX date field")
	}
	value := now.UTC().Format(dateFieldDisplayLayout(target.node))
	if value == cache.text.String() {
		return nil, nil
	}
	return []replacement{{start: cache.inner, end: cache.endStart, data: []byte(value)}}, nil
}
