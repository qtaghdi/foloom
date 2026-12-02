package docx

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

type controlIDCounts map[int64]int

func (p *documentPackage) contentControlIDs() (controlIDCounts, error) {
	used := controlIDCounts{}
	var visit func(*node)
	visit = func(n *node) {
		if n.is("sdtPr") && n.parent != nil && n.parent.is("sdt") {
			for _, property := range n.children {
				if property.is("id") {
					if id, err := parseControlID(property); err == nil {
						used[id]++
					}
				}
			}
		}
		for _, child := range n.children {
			visit(child)
		}
	}
	// Headers, footers, and notes can also contain saved content controls.
	for _, item := range p.parts {
		if !strings.HasSuffix(strings.ToLower(item.header.Name), ".xml") || !bytes.Contains(item.data, []byte("sdtPr")) {
			continue
		}
		root, err := parseXML(item.data)
		if err != nil {
			return nil, err
		}
		visit(root)
	}
	return used, nil
}

func readControlID(n *node) (int64, bool) {
	if n == nil || len(n.children) != 0 || strings.TrimSpace(n.text.String()) != "" {
		return 0, false
	}
	for _, attr := range n.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "val") {
			return 0, false
		}
	}
	id, err := parseControlID(n)
	return id, err == nil
}

func parseControlID(n *node) (int64, error) {
	return strconv.ParseInt(strings.Trim(n.attr("val"), " \t\r\n"), 10, 32)
}

func (ids controlIDCounts) allowsEdit(control *node) bool {
	if !ids.unique(control) {
		return false
	}
	if isRepeatSection(control) {
		for _, item := range control.child("sdtContent").children {
			if !ids.unique(item) {
				return false
			}
		}
	}
	return true
}

func (ids controlIDCounts) unique(control *node) bool {
	props := control.child("sdtPr")
	count := countChild(props, "id")
	if count == 0 {
		// Word permits an omitted ID. Keep it absent for otherwise editable controls.
		return true
	}
	id, valid := readControlID(props.child("id"))
	return count == 1 && valid && ids[id] == 1
}

func (p *documentPackage) protectAmbiguousControlEdits(blocks []Block, targets map[string]target) {
	var ids controlIDCounts
	var err error
	for _, block := range blocks {
		if block.Paragraph == nil {
			continue
		}
		for _, run := range block.Paragraph.Runs {
			control := targets[run.ID].node
			if run.Object == nil || control == nil || !control.is("sdt") {
				continue
			}
			if ids == nil && err == nil {
				ids, err = p.contentControlIDs()
			}
			if err == nil && ids.allowsEdit(control) {
				continue
			}
			run.Object.Editable = false
			if repeat := run.Object.RepeatSection; repeat != nil {
				repeat.Editable, repeat.StructuralEditable = false, false
			}
			// Later projections use the target to enable typed controls and bindings.
			delete(targets, run.ID)
		}
	}
}

func inlinePlainControl(id int64, text string) string {
	return fmt.Sprintf(`<dws:sdt xmlns:dws="%s"><dws:sdtPr><dws:id dws:val="%d"/><dws:text/></dws:sdtPr><dws:sdtContent><dws:r><dws:t xml:space="preserve">%s</dws:t></dws:r></dws:sdtContent></dws:sdt>`,
		wordNS, id, escapeText(text))
}

// controlLockMode distinguishes a deletion-only lock from a content lock.
// Reject malformed or opaque declarations before offering any edit.
func controlLockMode(props *node) (mode string, valid bool) {
	if countChild(props, "lock") > 1 {
		return "", false
	}
	lock := props.child("lock")
	if lock == nil {
		return "", true
	}
	if len(lock.children) != 0 || strings.TrimSpace(lock.text.String()) != "" {
		return "", false
	}
	for _, attr := range lock.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "val") {
			return "", false
		}
	}
	switch mode = lock.attr("val"); mode {
	case "unlocked":
		return "", true
	case "sdtLocked", "contentLocked", "sdtContentLocked":
		return mode, true
	default:
		return "", false
	}
}

func allowsControlValueEdit(props *node) bool {
	mode, valid := controlLockMode(props)
	return valid && (mode == "" || mode == "sdtLocked")
}

// These properties affect presentation or keyboard navigation, independently
// of the value. Retain the source markup when editing a typed control.
func controlPresentationProperty(property *node) bool {
	name := property.name
	if (name.Space != wordRepeatNS || name.Local != "appearance" && name.Local != "color") &&
		(name.Space != wordNS || name.Local != "tabIndex") {
		return false
	}
	if uniqueChildNS(property.parent, name.Space, name.Local) != property ||
		len(property.children) != 0 || strings.TrimSpace(property.text.String()) != "" {
		return false
	}
	namespace := wordNS
	if name.Local == "appearance" {
		namespace = wordRepeatNS
	}
	var value string
	for _, attr := range property.attrs {
		if isNamespaceAttribute(attr) {
			continue
		}
		if value != "" || attr.Name.Space != namespace || attr.Name.Local != "val" || attr.Value == "" {
			return false
		}
		value = attr.Value
	}
	switch name.Local {
	case "appearance":
		return value == "boundingBox" || value == "tags" || value == "hidden"
	case "color":
		if value == "auto" {
			return true
		}
		var rgb [3]byte
		if len(value) != len(rgb)*2 {
			return false
		}
		_, err := hex.Decode(rgb[:], []byte(value))
		return err == nil
	case "tabIndex":
		// Writer serializes the UNO unsigned tab order with a w:val attribute.
		_, err := strconv.ParseUint(value, 10, 32)
		return err == nil
	}
	return false
}

func plainControlText(control *node, data []byte) ([]*node, string, bool) {
	if !control.is("sdt") || strings.TrimSpace(control.text.String()) != "" ||
		strings.Contains(string(data[control.start:control.end]), "<!--") {
		return nil, "", false
	}
	props, content := control.child("sdtPr"), control.child("sdtContent")
	count := 2
	if control.child("sdtEndPr") != nil {
		count++
	}
	if props == nil || content == nil || len(control.children) != count ||
		strings.TrimSpace(content.text.String()) != "" || countChild(props, "text") != 1 || !allowsControlValueEdit(props) {
		return nil, "", false
	}
	for _, item := range props.children {
		switch {
		case item.is("rPr") || item.is("alias") || item.is("tag") || item.is("id") || item.is("placeholder") || item.is("text"):
		case item.is("lock") || item.is("dataBinding"):
		case item.name.Space == "http://schemas.microsoft.com/office/word/2012/wordml" &&
			(item.name.Local == "appearance" || item.name.Local == "color"):
		default:
			return nil, "", false
		}
	}
	binding := props.child("dataBinding")
	if binding != nil && (countChild(props, "dataBinding") != 1 || countChild(props, "id") != 1 ||
		!bindingUUID.MatchString(binding.attr("storeItemID"))) {
		return nil, "", false
	}
	texts, value := plainTextRunNodes(content.children)
	return texts, value, binding != nil
}

func plainTextRunNodes(runs []*node) ([]*node, string) {
	var texts []*node
	var value strings.Builder
	for _, run := range runs {
		if !run.is("r") || strings.TrimSpace(run.text.String()) != "" || run.has("rPrChange") {
			return nil, ""
		}
		if len(run.children) == 0 || (len(run.children) == 1 && run.child("rPr") != nil) {
			continue
		}
		text := run.child("t")
		if text == nil || len(text.children) != 0 || !plainTextAttributes(text) ||
			len(run.children) != 1 && (len(run.children) != 2 || run.child("rPr") == nil) ||
			!validText(text.text.String()) {
			return nil, ""
		}
		if value.Len()+text.text.Len() > 1024 {
			return nil, ""
		}
		texts = append(texts, text)
		value.WriteString(text.text.String())
	}
	return texts, value.String()
}

// Retain the common prefix and suffix in their original runs. Changed text
// inherits the run at the start of the edit or the last run when appending.
func plainRunTextEdits(data []byte, nodes []*node, oldText, newText string) ([]replacement, error) {
	before, after := []rune(oldText), []rune(newText)
	first := 0
	for first < len(before) && first < len(after) && before[first] == after[first] {
		first++
	}
	oldEnd, newEnd := len(before), len(after)
	for oldEnd > first && newEnd > first && before[oldEnd-1] == after[newEnd-1] {
		oldEnd--
		newEnd--
	}
	var edits []replacement
	offset := 0
	inserted := false
	for i, n := range nodes {
		old := []rune(n.text.String())
		end := offset + len(old)
		prefixEnd := min(end, max(offset, first))
		suffixStart := max(offset, min(end, oldEnd))
		value := string(before[offset:prefixEnd])
		if !inserted && (first < end || i == len(nodes)-1) {
			value += string(after[first:newEnd])
			inserted = true
		}
		value += string(before[suffixStart:end])
		offset = end
		if value == n.text.String() {
			continue
		}
		edit, err := replaceTextNode(data, n, value)
		if err != nil {
			return nil, err
		}
		edits = append(edits, edit)
	}
	return edits, nil
}
