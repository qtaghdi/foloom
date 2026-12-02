package docx

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

const wordRepeatNS = "http://schemas.microsoft.com/office/word/2012/wordml"
const maxRepeatItems = 32

type RepeatSectionPreview struct {
	Items              []string `json:"items"`
	Editable           bool     `json:"editable"`
	StructuralEditable bool     `json:"structuralEditable"`
	Truncated          bool     `json:"truncated,omitempty"`
}

type RepeatSectionEdit struct {
	Action string `json:"action" jsonschema:"update_text, duplicate, or delete"`
	Index  int    `json:"index" jsonschema:"One-based item number in the current repeatSection preview"`
}

type repeatItem struct {
	node, idNode, paragraph *node
	texts                   []*node
	text                    string
}

func isRepeatSection(n *node) bool {
	return n.is("sdt") && childNS(n.child("sdtPr"), wordRepeatNS, "repeatingSection") != nil
}

func isProjectedBodyBlock(n *node) bool {
	return n.is("p") || n.is("tbl") || isRepeatSection(n) || writerTOCCache(n) != nil || linkedPaginatedTOC(n) != nil
}

func projectRepeatSection(section *node, data []byte, writable bool) *ObjectInfo {
	out := &ObjectInfo{Kind: "control", Label: reviewText(section.child("sdtPr").child("alias").attr("val"), 160)}
	content := section.child("sdtContent")
	preview := &RepeatSectionPreview{Items: []string{}}
	if content != nil {
		for _, item := range content.children {
			if !item.is("sdt") {
				continue
			}
			if len(preview.Items) == maxRepeatItems {
				preview.Truncated = true
				break
			}
			var text string
			if itemContent := item.child("sdtContent"); itemContent != nil {
				text = textContent(itemContent)
			}
			preview.Items = append(preview.Items, reviewText(text, 1024))
		}
	}
	if writable {
		items, structure := repeatSectionItems(section, data)
		if len(items) != 0 {
			preview.Editable, preview.StructuralEditable = true, structure
			for index, item := range items {
				preview.Items[index] = item.text
			}
		}
	}
	out.RepeatSection = preview
	return out
}

func cleanRepeatPart(n *node) bool {
	return n != nil && onlyNamespaceAttributes(n) && strings.TrimSpace(n.text.String()) == ""
}

func cleanRepeatControl(n *node) bool {
	if n == nil || strings.TrimSpace(n.text.String()) != "" {
		return false
	}
	for _, attr := range n.attrs {
		if isNamespaceAttribute(attr) {
			continue
		}
		if attr.Name.Space != markupCompatNS || attr.Name.Local != "Ignorable" || strings.TrimSpace(attr.Value) == "" {
			return false
		}
		for _, prefix := range strings.Fields(attr.Value) {
			namespace := namespaceForPrefix(n, prefix)
			if namespace != wordRepeatNS && namespace != word2010NS {
				return false
			}
		}
	}
	return true
}

func readRepeatID(n *node) (int64, bool) {
	if n == nil || len(n.children) != 0 || strings.TrimSpace(n.text.String()) != "" {
		return 0, false
	}
	for _, attr := range n.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "val") {
			return 0, false
		}
	}
	id, err := strconv.ParseInt(n.attr("val"), 10, 32)
	return id, err == nil
}

func repeatControlNodes(control *node, repeatType string) (props, content, marker *node) {
	if !control.is("sdt") || !cleanRepeatControl(control) || len(control.children) != 2 {
		return nil, nil, nil
	}
	props, content = control.child("sdtPr"), control.child("sdtContent")
	if !cleanRepeatPart(props) || !cleanRepeatPart(content) || countChild(props, "id") != 1 {
		return nil, nil, nil
	}
	for _, child := range props.children {
		switch {
		case child.is("id"):
		case child.is("alias"), child.is("tag"):
			if len(child.children) != 0 || strings.TrimSpace(child.text.String()) != "" {
				return nil, nil, nil
			}
			for _, attr := range child.attrs {
				if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "val") {
					return nil, nil, nil
				}
			}
		case child.name.Space == wordRepeatNS && child.name.Local == repeatType && marker == nil:
			marker = child
		default:
			return nil, nil, nil
		}
	}
	if !cleanRepeatPart(marker) {
		return nil, nil, nil
	}
	return props, content, marker
}

func repeatSectionItems(section *node, data []byte) ([]repeatItem, bool) {
	if section.parent == nil || !section.parent.is("body") ||
		bytes.Contains(data[section.start:section.end], []byte("<!--")) {
		return nil, false
	}
	props, content, marker := repeatControlNodes(section, "repeatingSection")
	if marker == nil || len(content.children) == 0 || len(content.children) > maxRepeatItems {
		return nil, false
	}
	structure := true
	seen := map[string]bool{}
	for _, setting := range marker.children {
		if setting.name.Space != wordRepeatNS || seen[setting.name.Local] || len(setting.children) != 0 ||
			strings.TrimSpace(setting.text.String()) != "" {
			return nil, false
		}
		for _, attr := range setting.attrs {
			if !isNamespaceAttribute(attr) && (attr.Name.Space != wordRepeatNS || attr.Name.Local != "val") {
				return nil, false
			}
		}
		switch setting.name.Local {
		case "sectionTitle":
		case "doNotAllowInsertDeleteSection":
			switch attribute(setting, wordRepeatNS, "val") {
			case "", "1", "true", "on":
				structure = false
			case "0", "false", "off":
			default:
				return nil, false
			}
		default:
			return nil, false
		}
		seen[setting.name.Local] = true
	}
	parentID, valid := readRepeatID(props.child("id"))
	if !valid {
		return nil, false
	}
	ids := map[int64]bool{parentID: true}
	items := make([]repeatItem, 0, len(content.children))
	for _, item := range content.children {
		props, itemContent, marker := repeatControlNodes(item, "repeatingSectionItem")
		if marker == nil || len(marker.children) != 0 || len(itemContent.children) != 1 {
			return nil, false
		}
		idNode := props.child("id")
		id, valid := readRepeatID(idNode)
		if !valid || ids[id] {
			return nil, false
		}
		ids[id] = true
		p := itemContent.children[0]
		if !p.is("p") || !structuralParagraph(p, data) || p.has("numPr") ||
			strings.TrimSpace(p.text.String()) != "" {
			return nil, false
		}
		runs := p.children
		if len(runs) != 0 && runs[0].is("pPr") {
			runs = runs[1:]
		}
		texts, value := plainTextRunNodes(runs)
		if len(texts) == 0 {
			return nil, false
		}
		items = append(items, repeatItem{node: item, idNode: idNode, paragraph: p, texts: texts, text: value})
	}
	return items, structure
}

func (p *documentPackage) editRepeatSection(body *node, section target, operation Operation) ([]replacement, error) {
	if operation.RepeatSection == nil || operation.RepeatSection.Index < 1 ||
		section.kind != "repeat_section" || operation.EndTargetID != "" || operation.Paragraphs != nil {
		return nil, fmt.Errorf("invalid DOCX repeating section operation")
	}
	ranges, valid := contentControlRanges(body)
	if !valid || ranges[section.node] {
		return nil, fmt.Errorf("referenced DOCX repeating section is protected")
	}
	items, structure := repeatSectionItems(section.node, p.document)
	edit := operation.RepeatSection
	if edit.Index > len(items) {
		return nil, fmt.Errorf("protected or stale DOCX repeating item")
	}
	item := items[edit.Index-1]
	if operation.ExpectedText != item.text {
		return nil, fmt.Errorf("DOCX repeating item text mismatch")
	}
	switch edit.Action {
	case "update_text":
		if len(operation.Text) > 1024 || !validText(operation.Text) {
			return nil, fmt.Errorf("DOCX repeating item requires plain text of up to 1024 bytes")
		}
		return plainRunTextEdits(p.document, item.texts, item.text, operation.Text)
	case "duplicate":
		if structure && operation.Text == "" && len(items) < maxRepeatItems {
			return p.duplicateRepeatItem(body, item)
		}
	case "delete":
		if structure && operation.Text == "" && len(items) > 1 {
			return []replacement{{start: item.node.start, end: item.node.end}}, nil
		}
	}
	return nil, fmt.Errorf("DOCX repeating item structure is protected or out of bounds")
}

func (p *documentPackage) duplicateRepeatItem(body *node, item repeatItem) ([]replacement, error) {
	used, err := p.contentControlIDs()
	if err != nil {
		return nil, err
	}
	id := int64(1)
	for used[id] {
		id++
	}
	root := body.parent
	newParagraphID, err := usedParagraphIDs(root).reserve()
	if err != nil {
		return nil, err
	}
	open, close := newParagraphOpening(item.paragraph, p.document, newParagraphID)
	// The copied item stays in the same parent scope. Only the two native IDs
	// change. Run formatting and all non-target item nodes remain verbatim.
	const idPrefix = "foloomRepeat"
	freshID := "<" + idPrefix + ":id xmlns:" + idPrefix + `="` + wordNS + `" ` + idPrefix + `:val="` + strconv.FormatInt(id, 10) + `"/>`
	var clone bytes.Buffer
	clone.Write(p.document[item.node.start:item.idNode.start])
	clone.WriteString(freshID)
	clone.Write(p.document[item.idNode.end:item.paragraph.start])
	clone.WriteString(open)
	clone.Write(p.document[item.paragraph.inner:item.paragraph.endStart])
	clone.WriteString(close)
	clone.Write(p.document[item.paragraph.end:item.node.end])
	return []replacement{{start: item.node.end, end: item.node.end, data: clone.Bytes()}}, nil
}
