package docx

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
)

func markSectionParagraphMerges(root *node, paragraphs map[*node]*Paragraph, targets map[string]target) {
	body := root.child("body")
	var ranges map[*node]bool
	var rangesChecked, rangesValid bool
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
		if len(bytes.TrimSpace(root.source[left.end:right.start])) != 0 {
			continue
		}
		if t.run == nil && removableEmptySectionParagraph(right, root.source) {
			// In the empty form only the section properties need to move.
			// Keep any direct paragraph formatting on the preceding text.
			props := left.child("pPr")
			if textContent(left) == "" || props != nil && len(props.attrs) != 0 {
				continue
			}
			if !rangesChecked {
				ranges, rangesValid = contentControlRanges(body)
				rangesChecked = true
			}
			if !rangesValid || ranges[left] || ranges[right] {
				continue
			}
		} else if !t.splitSectionParagraph || t.run != right.children[1] ||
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

func removableEmptySectionParagraph(p *node, data []byte) bool {
	props := p.child("pPr")
	section := props.child("sectPr")
	return section != nil && len(p.children) == 1 && len(props.children) == 1 &&
		len(props.attrs) == 0 && !section.has("sectPrChange") &&
		structuralParagraphContents(p, data, "", section)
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
	leftProps, rightProps := left.child("pPr"), right.child("pPr")
	if leftProps != nil {
		leftBody = leftProps.end
	}
	var result bytes.Buffer
	result.WriteString(opening)
	if t.run == nil && leftProps != nil {
		// Retain the left paragraph properties and append the original
		// section element as their last child.
		section := rightProps.child("sectPr")
		open, close := scopedOpeningWithin(leftProps, left, data, false)
		result.WriteString(open)
		if leftProps.inner < leftProps.endStart {
			result.Write(data[leftProps.inner:leftProps.endStart])
		}
		result.Write(data[section.start:section.end])
		result.WriteString(close)
	} else {
		result.Write(data[rightProps.start:rightProps.end])
	}
	result.Write(data[leftBody:left.endStart])
	result.Write(data[left.end:right.start])
	result.Write(data[rightProps.end:right.endStart])
	result.Write(data[left.endStart:left.end])
	return replacement{start: left.start, end: right.end, data: result.Bytes()}, nil
}
