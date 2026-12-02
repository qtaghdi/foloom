package docx

import (
	"fmt"
	"strings"
)

func (p *documentPackage) editBookmark(data []byte, t target, edit ReferenceEdit, index *bookmarkIndex) ([]replacement, error) {
	deleting := edit.Action == "delete_bookmark"
	if t.kind != "bookmark_paragraph" || edit.Text != "" || edit.URL != "" || !validBookmarkTarget(edit.Bookmark) ||
		deleting && edit.NewBookmark != "" || !deleting && (!bookmarkName.MatchString(edit.NewBookmark) || edit.NewBookmark == edit.Bookmark) {
		return nil, fmt.Errorf("invalid DOCX bookmark edit")
	}
	if !deleting && !strings.EqualFold(edit.Bookmark, edit.NewBookmark) && index.names[strings.ToLower(edit.NewBookmark)] != 0 {
		return nil, fmt.Errorf("duplicate DOCX bookmark name")
	}
	var start *node
	for _, marker := range t.paragraph.children {
		if marker.is("bookmarkStart") && marker.attr("name") == edit.Bookmark && index.safeStart(marker) {
			start = marker
			break
		}
	}
	if start == nil {
		return nil, fmt.Errorf("DOCX bookmark target has changed")
	}
	var edits []replacement
	display := ""
	var number *string
	if deleting {
		display = bookmarkedPlainText(index, start)
		end := index.ends[start.attr("id")][0]
		edits = []replacement{{start: start.start, end: start.end}, {start: end.start, end: end.end}}
	} else {
		raw, err := patchScalarProperty(start, data, "bookmarkStart", wordNS, map[string]string{"name": edit.NewBookmark}, nil)
		if err != nil {
			return nil, err
		}
		edits = []replacement{{start.start, start.end, []byte(raw)}}
	}
	cachedFieldText := func(kind string) (string, error) {
		switch {
		case kind == "PAGEREF":
			return "", nil
		case kind == "number" && deleting:
			if number == nil {
				value, err := p.bookmarkNumberText(t.paragraph.parent.parent, index, edit.Bookmark)
				if err != nil {
					return "", err
				}
				number = &value
			}
			return *number, nil
		default:
			return display, nil
		}
	}
	var walk func(*node, bool) error
	walk = func(n *node, main bool) error {
		if main && n.is("p") {
			if field := findComplexFieldResult(n, data); field != nil {
				kind, bookmark, _ := bookmarkFieldInstruction(field.instruction)
				if bookmark == "" {
					return fmt.Errorf("DOCX bookmark edit requires a document without opaque fields")
				}
				if strings.EqualFold(bookmark, edit.Bookmark) {
					cachedText, err := cachedFieldText(kind)
					if err != nil {
						return err
					}
					updated, err := patchComplexBookmarkField(data, field, deleting, edit.NewBookmark, cachedText)
					if err != nil {
						return err
					}
					edits = append(edits, updated...)
				}
				for _, child := range n.children {
					if child.start >= field.runs[0].start && child.end <= field.runs[len(field.runs)-1].end {
						continue
					}
					if err := walk(child, main); err != nil {
						return err
					}
				}
				return nil
			}
		}
		switch {
		case n.is("fldChar") || n.is("instrText") || n.is("delInstrText"):
			return fmt.Errorf("DOCX bookmark edit requires a document without opaque fields")
		case n.is("fldSimple"):
			kind, bookmark, _ := bookmarkFieldTarget(n)
			if bookmark == "" && pageFieldInstruction(n) == "" && tocObjectKind(n) == "" && dateFieldDisplayLayout(n) == "" && !supportedFigureSequence(n.attr("instr")) {
				return fmt.Errorf("DOCX bookmark edit requires a document without opaque fields")
			}
			if bookmark != "" && strings.EqualFold(bookmark, edit.Bookmark) {
				if !main {
					return fmt.Errorf("protected DOCX bookmark field outside body")
				}
				cachedText, err := cachedFieldText(kind)
				if err != nil {
					return err
				}
				result, err := patchBookmarkField(data, n, deleting, edit.NewBookmark, cachedText)
				if err != nil {
					return err
				}
				edits = append(edits, result)
			}
		case !main && n.is("bookmarkStart") &&
			(strings.EqualFold(n.attr("name"), edit.Bookmark) || !deleting && strings.EqualFold(n.attr("name"), edit.NewBookmark)):
			return fmt.Errorf("DOCX bookmark name exists in another story")
		case n.is("hyperlink") && strings.EqualFold(n.attr("anchor"), edit.Bookmark):
			if attribute(n, officeRelNS, "id") == "" {
				if !main || n.attr("docLocation") != "" || protectedLink(n) {
					return fmt.Errorf("protected DOCX bookmark reference")
				}
				if deleting {
					unlinked, err := unlinkReference(data, target{kind: "hyperlink", node: n}, ReferenceEdit{Action: "unlink"})
					if err != nil {
						return err
					}
					edits = append(edits, unlinked...)
					return nil
				}
				open, close := scopedOpening(n, data, false)
				open, err := patchOpeningAttributes(open, wordNS, map[string]string{"anchor": edit.NewBookmark}, nil)
				if err != nil {
					return err
				}
				content := ""
				if n.inner < n.endStart {
					content = string(data[n.inner:n.endStart])
				}
				edits = append(edits, replacement{n.start, n.end, []byte(open + content + close)})
			}
		}
		for _, child := range n.children {
			if err := walk(child, main); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(t.paragraph.parent.parent, true); err != nil {
		return nil, err
	}
	for _, part := range p.parts {
		name := part.header.Name
		if name == "word/document.xml" || !strings.HasSuffix(strings.ToLower(name), ".xml") {
			continue
		}
		root, err := parseXML(part.data)
		if err != nil {
			return nil, err
		}
		if err := walk(root, false); err != nil {
			return nil, err
		}
	}
	return edits, nil
}
