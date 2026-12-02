package docx

import (
	"encoding/xml"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
)

func validateParagraphFormat(f *ParagraphFormat) error {
	if f == nil {
		return nil
	}
	if err := validateTabs(f.Tabs); err != nil {
		return err
	}
	if f.List != nil && (f.List.Level < 0 || f.List.Level > 8 || f.List.ID < 0 || f.List.ID > 2147483647) {
		return fmt.Errorf("invalid DOCX paragraph list")
	}
	if f.StyleID != nil && !styleText(*f.StyleID, true) {
		return fmt.Errorf("invalid DOCX paragraph style reference")
	}
	if f.Align != "" && f.Align != "start" && f.Align != "end" && f.Align != "center" && f.Align != "justify" {
		return fmt.Errorf("invalid DOCX paragraph alignment")
	}
	for _, v := range []*int{f.Left, f.Right} {
		if v != nil && (*v < -14400 || *v > 14400) {
			return fmt.Errorf("DOCX paragraph indent exceeds bounds")
		}
	}
	for _, v := range []*int{f.FirstLine, f.Hanging} {
		if v != nil && (*v < 0 || *v > 14400) {
			return fmt.Errorf("invalid DOCX first-line indent")
		}
	}
	if f.FirstLine != nil && f.Hanging != nil {
		return fmt.Errorf("first-line and hanging indent must be separate choices")
	}
	for _, v := range []*int{f.Before, f.After} {
		if v != nil && (*v < 0 || *v > 2880) {
			return fmt.Errorf("DOCX paragraph spacing exceeds bounds")
		}
	}
	if f.LineRule != "" && f.LineRule != "auto" && f.LineRule != "exact" && f.LineRule != "atLeast" {
		return fmt.Errorf("invalid DOCX line spacing rule")
	}
	if f.Line == nil && f.LineRule != "" {
		return fmt.Errorf("DOCX line rule requires line spacing")
	}
	if f.Line != nil {
		lo, hi := 120, 2400
		if f.LineRule != "" && f.LineRule != "auto" {
			lo, hi = 20, 2880
		}
		if *f.Line < lo || *f.Line > hi {
			return fmt.Errorf("DOCX line spacing exceeds bounds")
		}
	}
	if f.TextDirection != "" && f.TextDirection != "lrTb" && f.TextDirection != "tbRl" && f.TextDirection != "btLr" {
		return fmt.Errorf("invalid DOCX text direction")
	}
	return nil
}

// Rebuild only a named scalar property. RawToken retains namespace prefixes,
// including unknown attributes, after scopedOpening supplies inherited bindings.
func patchProperty(n *node, data []byte, name string, values map[string]string, remove []string) (string, error) {
	return patchScalarProperty(n, data, name, wordNS, values, remove)
}

func patchScalarProperty(n *node, data []byte, name, namespace string, values map[string]string, remove []string) (string, error) {
	opening, closing := `<dwf:`+name+` xmlns:dwf="`+wordNS+`">`, `</dwf:`+name+`>`
	if n != nil {
		if len(n.children) != 0 || strings.TrimSpace(n.text.String()) != "" {
			return "", fmt.Errorf("opaque DOCX property cannot be changed")
		}
		opening, closing = scopedOpening(n, data, false)
	}
	opening, err := patchOpeningAttributes(opening, namespace, values, remove)
	if err != nil {
		return "", err
	}
	return opening + closing, nil
}

func patchOpeningAttributes(opening, namespace string, values map[string]string, remove []string) (string, error) {
	token, err := xml.NewDecoder(strings.NewReader(opening)).RawToken()
	if err != nil {
		return "", err
	}
	start, ok := token.(xml.StartElement)
	if !ok {
		return "", fmt.Errorf("invalid DOCX property opening")
	}
	scope := map[string]string{}
	for _, a := range start.Attr {
		if a.Name.Space == "xmlns" {
			scope[a.Name.Local] = a.Value
		} else if a.Name.Local == "xmlns" && a.Name.Space == "" {
			scope[""] = a.Value
		}
	}
	prefix := "dwf"
	for scope[prefix] != "" && scope[prefix] != namespace {
		prefix += "f"
	}
	qualified := func(n xml.Name) string {
		if n.Space != "" {
			return n.Space + ":" + n.Local
		}
		return n.Local
	}
	var out strings.Builder
	out.WriteString("<" + qualified(start.Name))
	removes := map[string]bool{}
	for _, k := range remove {
		removes[k] = true
	}
	for k := range values {
		removes[k] = true
	}
	for _, a := range start.Attr {
		if removes[a.Name.Local] && (a.Name.Space == "" && namespace == "" || a.Name.Space != "" && scope[a.Name.Space] == namespace) {
			continue
		}
		out.WriteString(" " + qualified(a.Name) + `="` + escapeText(a.Value) + `"`)
	}
	if namespace != "" && scope[prefix] != namespace {
		out.WriteString(` xmlns:` + prefix + `="` + namespace + `"`)
	}
	keys := []string{}
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if namespace == "" {
		prefix = ""
	} else {
		prefix += ":"
	}
	for _, k := range keys {
		out.WriteString(" " + prefix + k + `="` + escapeText(values[k]) + `"`)
	}
	out.WriteString(">")
	return out.String(), nil
}
func paragraphProperties(props *node, data []byte, f *ParagraphFormat, inherit ...string) (string, error) {
	if err := validateParagraphFormat(f); err != nil {
		return "", err
	}
	if f == nil && len(inherit) == 0 {
		if props == nil {
			return "", nil
		}
		return string(data[props.start:props.end]), nil
	}
	if f == nil {
		f = &ParagraphFormat{}
	}
	updates := map[string]string{}
	seenClears := map[string]bool{}
	var clearIndent, clearSpacing []string
	for _, key := range inherit {
		if seenClears[key] {
			return "", fmt.Errorf("duplicate DOCX paragraph style property to inherit")
		}
		seenClears[key] = true
		name := ""
		conflict := false
		switch key {
		case "align":
			name, conflict = "jc", f.Align != ""
		case "bidi":
			name, conflict = "bidi", f.Bidi != nil
		case "textDirection":
			name, conflict = "textDirection", f.TextDirection != ""
		case "left":
			clearIndent = append(clearIndent, "left", "start", "leftChars", "startChars")
			conflict = f.Left != nil
		case "right":
			clearIndent = append(clearIndent, "right", "end", "rightChars", "endChars")
			conflict = f.Right != nil
		case "firstLine":
			clearIndent = append(clearIndent, "firstLine", "firstLineChars", "hanging", "hangingChars")
			conflict = f.FirstLine != nil || f.Hanging != nil
		case "before":
			clearSpacing = append(clearSpacing, "before", "beforeLines", "beforeAutospacing")
			conflict = f.Before != nil
		case "after":
			clearSpacing = append(clearSpacing, "after", "afterLines", "afterAutospacing")
			conflict = f.After != nil
		case "line":
			clearSpacing = append(clearSpacing, "line", "lineRule")
			conflict = f.Line != nil
		default:
			return "", fmt.Errorf("unknown DOCX paragraph style property to inherit")
		}
		if conflict || name != "" && !removableParagraphProperty(props, name) {
			return "", fmt.Errorf("invalid or protected DOCX paragraph style property to inherit")
		}
		if name != "" && props.child(name) != nil {
			updates[name] = ""
		}
	}
	set := func(name string, values map[string]string, remove ...string) error {
		if countChild(props, name) > 1 {
			return fmt.Errorf("duplicate DOCX paragraph property cannot be changed")
		}
		existing := props.child(name)
		if len(values) == 0 {
			if existing == nil {
				return nil
			}
			if len(existing.children) != 0 || strings.TrimSpace(existing.text.String()) != "" {
				return fmt.Errorf("opaque DOCX property cannot be changed")
			}
			changed, remaining := false, false
			for _, attr := range existing.attrs {
				if attr.Name.Space == wordNS && slices.Contains(remove, attr.Name.Local) {
					changed = true
				} else if !isNamespaceAttribute(attr) {
					remaining = true
				}
			}
			if !changed {
				return nil
			}
			if !remaining {
				updates[name] = ""
				return nil
			}
		}
		value, err := patchProperty(existing, data, name, values, remove)
		if err == nil {
			updates[name] = value
		}
		return err
	}
	if len(f.Tabs) > 0 {
		if countChild(props, "tabs") > 1 {
			return "", fmt.Errorf("duplicate DOCX tab properties")
		}
		changed, err := patchTabs(props.child("tabs"), data, f.Tabs)
		if err != nil {
			return "", err
		}
		updates["tabs"] = changed
	}
	if f.List != nil {
		if countChild(props, "numPr") > 1 {
			return "", fmt.Errorf("duplicate DOCX numbering properties")
		}
		changed, err := patchParagraphList(props.child("numPr"), data, f.List)
		if err != nil {
			return "", err
		}
		updates["numPr"] = changed
	}
	if f.StyleID != nil {
		updates["pStyle"] = ""
		if *f.StyleID != "" {
			if err := set("pStyle", map[string]string{"val": *f.StyleID}); err != nil {
				return "", err
			}
		}
	}
	if f.Align != "" {
		value := f.Align
		if value == "justify" {
			value = "both"
		}
		if err := set("jc", map[string]string{"val": value}); err != nil {
			return "", err
		}
	}
	ind := map[string]string{}
	remove := clearIndent
	for _, pair := range []struct {
		name    string
		value   *int
		aliases []string
	}{{"left", f.Left, []string{"start", "startChars", "leftChars"}}, {"right", f.Right, []string{"end", "endChars", "rightChars"}}, {"firstLine", f.FirstLine, []string{"firstLineChars", "hanging", "hangingChars"}}, {"hanging", f.Hanging, []string{"hangingChars", "firstLine", "firstLineChars"}}} {
		if pair.value != nil {
			ind[pair.name] = strconv.Itoa(*pair.value)
			remove = append(remove, pair.aliases...)
		}
	}
	if len(ind) > 0 || len(clearIndent) > 0 {
		if err := set("ind", ind, remove...); err != nil {
			return "", err
		}
	}
	spacing := map[string]string{}
	remove = clearSpacing
	if f.Before != nil {
		spacing["before"] = strconv.Itoa(*f.Before)
		remove = append(remove, "beforeLines", "beforeAutospacing")
	}
	if f.After != nil {
		spacing["after"] = strconv.Itoa(*f.After)
		remove = append(remove, "afterLines", "afterAutospacing")
	}
	if f.Line != nil {
		spacing["line"] = strconv.Itoa(*f.Line)
		rule := f.LineRule
		if rule == "" {
			rule = "auto"
		}
		spacing["lineRule"] = rule
	}
	if len(spacing) > 0 || len(clearSpacing) > 0 {
		if err := set("spacing", spacing, remove...); err != nil {
			return "", err
		}
	}
	if f.Bidi != nil {
		v := "0"
		if *f.Bidi {
			v = "1"
		}
		if err := set("bidi", map[string]string{"val": v}); err != nil {
			return "", err
		}
	}
	if f.TextDirection != "" {
		if err := set("textDirection", map[string]string{"val": f.TextDirection}); err != nil {
			return "", err
		}
	}
	if len(updates) == 0 {
		if props == nil {
			return "", nil
		}
		return string(data[props.start:props.end]), nil
	}
	opening, closing := `<dwf:pPr xmlns:dwf="`+wordNS+`">`, `</dwf:pPr>`
	if props != nil {
		opening, closing = scopedOpening(props, data, false)
	}
	type chunk struct{ name, raw string }
	chunks := []chunk{}
	if props != nil {
		for _, c := range props.children {
			if _, changed := updates[c.name.Local]; c.name.Space != wordNS || !changed {
				chunks = append(chunks, chunk{c.name.Local, string(data[c.start:c.end])})
			}
		}
	}
	for name, raw := range updates {
		chunks = append(chunks, chunk{name, raw})
	}
	order := strings.Fields("pStyle keepNext keepLines pageBreakBefore framePr widowControl numPr suppressLineNumbers pBdr shd tabs suppressAutoHyphens kinsoku wordWrap overflowPunct topLinePunct autoSpaceDE autoSpaceDN bidi adjustRightInd snapToGrid spacing ind contextualSpacing mirrorIndents suppressOverlap jc textDirection textAlignment textboxTightWrap outlineLvl divId cnfStyle rPr sectPr pPrChange")
	rank := map[string]int{}
	for i, n := range order {
		rank[n] = i
	}
	sort.SliceStable(chunks, func(i, j int) bool { return rank[chunks[i].name] < rank[chunks[j].name] })
	var content strings.Builder
	content.WriteString(opening)
	for _, c := range chunks {
		content.WriteString(c.raw)
	}
	content.WriteString(closing)
	return content.String(), nil
}

func removableParagraphProperty(props *node, name string) bool {
	property := props.child(name)
	if property == nil {
		return true
	}
	if countChild(props, name) != 1 || len(property.children) != 0 || strings.TrimSpace(property.text.String()) != "" {
		return false
	}
	values := 0
	for _, attr := range property.attrs {
		if isNamespaceAttribute(attr) {
			continue
		}
		if attr.Name.Space != wordNS || attr.Name.Local != "val" {
			return false
		}
		values++
	}
	return values <= 1
}
