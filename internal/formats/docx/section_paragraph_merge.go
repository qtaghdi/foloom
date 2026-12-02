package docx

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
)

func markSectionParagraphMerges(root *node, paragraphs map[*node]*Paragraph, targets map[string]target) {
	body := root.child("body")
	for i, right := range body.children {
		if i == 0 || !right.is("p") || right.child("pPr").child("sectPr") == nil {
			continue
		}
		left := body.children[i-1]
		a, b := paragraphs[left], paragraphs[right]
		if a == nil || b == nil || !a.StructureEditable || a.List != nil || b.List != nil ||
			a.PageBreakBefore || a.PageBreakAfter || a.ColumnBreakAfter || b.PageBreakBefore ||
			b.PageBreakAfter || b.ColumnBreakAfter || len(a.Runs) == 0 || len(b.Runs) == 0 {
			continue
		}
		first := &b.Runs[0]
		t := targets[first.ID]
		if !t.splitSectionParagraph || t.run != right.children[1] ||
			len(bytes.TrimSpace(root.source[left.end:right.start])) != 0 ||
			!matchingSectionMergeProperties(left, right, root.source) {
			continue
		}
		if _, ok := sectionMergeOpening(left, right, root.source); !ok {
			continue
		}
		first.MergeSectionParagraph = true
		t.mergeSectionPrevious = left
		targets[first.ID] = t
	}
}

func matchingSectionMergeProperties(left, right *node, data []byte) bool {
	a, b := left.child("pPr"), right.child("pPr")
	section := b.child("sectPr")
	if a == nil {
		return len(b.children) == 1 && onlyNamespaceAttributes(b)
	}
	if len(a.children) == 0 && len(b.children) == 1 && onlyNamespaceAttributes(a) && onlyNamespaceAttributes(b) {
		return true
	}
	n := section.start - b.start
	raw := data[a.start:a.end]
	return len(raw) >= n && bytes.Equal(raw[:n], data[b.start:section.start]) &&
		bytes.Equal(raw[n:], data[section.end:b.end])
}

// Move the right runs and section properties without rewriting their bytes.
// Compatible namespace aliases declared on the right follow them.
func sectionMergeOpening(left, right *node, data []byte) (string, bool) {
	local := func(n *node) map[string]string {
		result := map[string]string{}
		for _, a := range n.attrs {
			if a.Name.Space == "xmlns" {
				result[a.Name.Local] = a.Value
			} else if a.Name.Space == "" && a.Name.Local == "xmlns" {
				result[""] = a.Value
			}
		}
		return result
	}
	a, b := local(left), local(right)
	if av, aok := a[""]; aok {
		if bv, bok := b[""]; !bok || av != bv {
			return "", false
		}
	} else if _, bok := b[""]; bok {
		return "", false
	}
	for prefix, uri := range a {
		if prefix != "" && namespaceForPrefix(right, prefix) != uri {
			return "", false
		}
	}
	prefixes := []string{}
	for prefix, uri := range b {
		old := namespaceForPrefix(left, prefix)
		if prefix == "" || old == uri {
			continue
		}
		if old != "" || uri == "" {
			return "", false
		}
		prefixes = append(prefixes, prefix)
	}
	sort.Strings(prefixes)
	var opening strings.Builder
	opening.Write(data[left.start : left.inner-1])
	for _, prefix := range prefixes {
		opening.WriteString(" xmlns:" + prefix + `="` + escapeText(b[prefix]) + `"`)
	}
	opening.WriteByte('>')
	return opening.String(), true
}

func mergeSectionParagraph(data []byte, t target, op Operation) (replacement, error) {
	left, right := t.mergeSectionPrevious, t.paragraph
	if left == nil || op.Text != "" || op.ExpectedText != t.text {
		return replacement{}, fmt.Errorf("protected or stale DOCX section paragraph merge")
	}
	opening, ok := sectionMergeOpening(left, right, data)
	if !ok {
		return replacement{}, fmt.Errorf("DOCX section paragraphs have conflicting namespace scopes")
	}
	leftBody := left.inner
	if properties := left.child("pPr"); properties != nil {
		leftBody = properties.end
	}
	rightProps := right.child("pPr")
	var result bytes.Buffer
	result.WriteString(opening)
	result.Write(data[rightProps.start:rightProps.end])
	result.Write(data[leftBody:left.endStart])
	result.Write(data[left.end:right.start])
	result.Write(data[rightProps.end:right.endStart])
	result.Write(data[left.endStart:left.end])
	return replacement{start: left.start, end: right.end, data: result.Bytes()}, nil
}
