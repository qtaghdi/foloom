package docx

import (
	"fmt"
	"strings"
)

func plainInlineTextBox(t target, data []byte) bool {
	return inlineTextBoxSizeNodes(t, data) != nil && canRemoveTextBoxRun(t.node, data)
}

func canRemoveTextBoxRun(n *node, data []byte) bool {
	return !textBoxHasRelatedContent(n) && !strings.Contains(string(data[n.start:n.end]), "<!--")
}

func textBoxHasRelatedContent(n *node) bool {
	for _, attr := range n.attrs {
		if attr.Name.Space == officeRelNS {
			return true
		}
	}
	for _, child := range n.children {
		if textBoxHasRelatedContent(child) {
			return true
		}
	}
	return false
}

func deleteTextBox(t target, data []byte) (replacement, error) {
	if !plainInlineTextBox(t, data) {
		return replacement{}, fmt.Errorf("invalid or unsupported DOCX text-box deletion")
	}
	ranges, valid := contentControlRanges(t.paragraph.parent)
	if !valid || ranges[t.paragraph] {
		return replacement{}, fmt.Errorf("protected DOCX text-box deletion")
	}
	// The box occupies one run. Its surrounding runs, paragraph properties
	// and relationship parts are untouched, including in a mixed paragraph.
	return replacement{start: t.node.start, end: t.node.end}, nil
}
