package docx

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const revisionDateUTCNamespace = "http://schemas.microsoft.com/office/word/2023/wordml/word16du"

func reviewTextRevision(n *node, data []byte) *ObjectInfo {
	if n == nil || (!n.is("ins") && !n.is("del")) || len(n.children) == 0 ||
		strings.TrimSpace(n.text.String()) != "" || strings.Contains(string(data[n.start:n.end]), "<!--") {
		return nil
	}
	id, err := strconv.ParseInt(n.attr("id"), 10, 32)
	if err != nil || id < 0 {
		return nil
	}
	for _, attr := range n.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS ||
			attr.Name.Local != "id" && attr.Name.Local != "author" && attr.Name.Local != "date") {
			return nil
		}
	}
	kind, textName := "tracked_insert", "t"
	if n.is("del") {
		kind, textName = "tracked_delete", "delText"
	}
	var text strings.Builder
	for _, run := range n.children {
		if !run.is("r") || strings.TrimSpace(run.text.String()) != "" {
			return nil
		}
		for _, attr := range run.attrs {
			if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || !strings.HasPrefix(attr.Name.Local, "rsid")) {
				return nil
			}
		}
		if countChild(run, "rPr") > 1 {
			return nil
		}
		for _, child := range run.children {
			if child.is("rPr") && child == run.children[0] && !child.has("rPrChange") {
				continue
			}
			if !child.is(textName) || len(child.children) != 0 || !plainTextAttributes(child) || !validText(child.text.String()) {
				return nil
			}
			text.WriteString(child.text.String())
		}
	}
	if text.Len() == 0 || text.Len() > maxTextBytes {
		return nil
	}
	return trackedTextPreview(n, kind, text.String())
}

func trackedTextPreview(n *node, kind, text string) *ObjectInfo {
	date := ""
	for _, candidate := range []string{attribute(n, revisionDateUTCNamespace, "dateUtc"), n.attr("date")} {
		if parsed, err := time.Parse(time.RFC3339Nano, candidate); err == nil {
			date = parsed.UTC().Format(time.RFC3339)
			break
		}
	}
	return &ObjectInfo{Kind: kind, Text: reviewText(text, 1024), Author: reviewText(n.attr("author"), 160), Date: date}
}

func protectedTextRevision(n *node) *ObjectInfo {
	kind, reason := "tracked_insert", "unsupported_structure"
	switch {
	case n.is("del"):
		kind = "tracked_delete"
	case n.is("moveFrom"):
		kind, reason = "tracked_move_from", "linked_move"
	case n.is("moveTo"):
		kind, reason = "tracked_move_to", "linked_move"
	}
	// Read recognized text leaves from this wrapper only. A nested revision,
	// drawing, or field instruction does not describe the outer change.
	var text strings.Builder
	var visit func(*node)
	visit = func(child *node) {
		if text.Len() > 4096 {
			return
		}
		switch {
		case child.is("t"), child.is("delText"):
			if len(child.children) == 0 && child.parent.is("r") {
				text.WriteString(child.text.String())
			}
		case child.is("tab"), child.is("br"):
			if child.parent.is("r") {
				text.WriteString(textContent(child))
			}
		case child.is("r"), child.is("hyperlink"):
			for _, item := range child.children {
				visit(item)
			}
		}
	}
	for _, child := range n.children {
		visit(child)
	}
	out := trackedTextPreview(n, kind, text.String())
	out.RevisionReadOnly = reason
	return out
}

func revisionReplacement(data []byte, t target, operation string) (replacement, error) {
	if t.kind == "tracked_format" {
		return formatRevisionReplacement(data, t, operation)
	}
	n := t.node
	if t.kind != "tracked_text" || reviewTextRevision(n, data) == nil {
		return replacement{}, fmt.Errorf("protected DOCX tracked revision")
	}
	keepText := n.is("ins") == (operation == "accept_revision")
	edit := replacement{start: n.start, end: n.end}
	if !keepText {
		return edit, nil
	}
	var contents strings.Builder
	for _, run := range n.children {
		open, close := scopedOpening(run, data, false)
		contents.WriteString(open)
		if n.is("ins") {
			contents.Write(data[run.inner:run.endStart])
		} else {
			for _, child := range run.children {
				if child.is("delText") {
					contents.WriteString(inlineXML(child.text.String()))
				} else {
					contents.Write(data[child.start:child.end])
				}
			}
		}
		contents.WriteString(close)
	}
	edit.data = []byte(contents.String())
	return edit, nil
}

func trackableRun(run *node, texts []*node, data []byte) bool {
	if len(texts) != 1 || !plainTextAttributes(texts[0]) ||
		(strings.TrimSpace(texts[0].text.String()) == "" || len(texts[0].text.String()) > 1024 ||
			!validText(texts[0].text.String())) ||
		(len(run.children) != 1 && (len(run.children) != 2 || !run.children[0].is("rPr"))) ||
		strings.Contains(string(data[run.start:run.end]), "<!--") {
		return false
	}
	for _, attr := range run.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || !strings.HasPrefix(attr.Name.Local, "rsid")) {
			return false
		}
	}
	return true
}

// Reserve Word IDs in existing stories before adding review annotations.
func (p *documentPackage) revisionIDs(root *node) map[int64]bool {
	used := map[int64]bool{}
	var visit func(*node)
	visit = func(n *node) {
		if id, err := strconv.ParseInt(n.attr("id"), 10, 32); err == nil {
			used[id] = true
		}
		for _, child := range n.children {
			visit(child)
		}
	}
	visit(root)
	for _, part := range p.parts {
		name := part.header.Name
		if name == "word/document.xml" || !strings.HasPrefix(name, "word/") || !strings.HasSuffix(name, ".xml") {
			continue
		}
		other, err := parseXML(part.data)
		if err == nil && other.name.Space == wordNS {
			visit(other)
		}
	}
	return used
}

func trackedTextEdit(data []byte, t target, op Operation, author, date string, used map[int64]bool, nextID *int64) (replacement, error) {
	if !t.trackable || t.kind != "replace_run_text" || t.text != op.ExpectedText ||
		t.text == op.Text || len(op.Text) > 1024 || !validText(op.Text) {
		return replacement{}, fmt.Errorf("invalid or stale DOCX tracked text")
	}
	run := t.run
	open, close := scopedOpening(run, data, false)
	props := ""
	if node := run.child("rPr"); node != nil {
		props = string(data[node.start:node.end])
	}
	wrap := func(kind, value string) string {
		for used[*nextID] {
			(*nextID)++
		}
		id := *nextID
		used[id] = true
		return fmt.Sprintf(`<dwr:%s xmlns:dwr="%s" dwr:id="%d" dwr:author="%s" dwr:date="%s">%s%s%s%s</dwr:%s>`,
			kind, wordNS, id, author, date, open, props, value, close, kind)
	}
	value := wrap("del", `<dwr:delText xmlns:dwr="`+wordNS+`" xml:space="preserve">`+escapeText(t.text)+`</dwr:delText>`)
	if op.Text != "" {
		value += wrap("ins", inlineXML(op.Text))
	}
	return replacement{start: run.start, end: run.end, data: []byte(value)}, nil
}
