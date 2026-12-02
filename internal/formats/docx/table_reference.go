package docx

import (
	"fmt"
	"strconv"
	"strings"
)

const tableBookmarkPrefix = "FoloomTable"

type tableCaptionReference struct {
	first, last, value, bookmark *node
	label                        string
}

// Only one ordinary SEQ field and its visible label may occupy the caption.
// Writer puts its field markers and result in separate runs.
func readTableCaptionReference(paragraph *node, data []byte) tableCaptionReference {
	if paragraph == nil || !paragraph.is("p") || !paragraph.parent.is("body") || !plainComplexFieldParagraph(paragraph) ||
		strings.Contains(string(data[paragraph.start:paragraph.end]), "<!--") {
		return tableCaptionReference{}
	}
	keepNext := paragraph.child("pPr").child("keepNext")
	if keepNext == nil || !onOff(keepNext.attr("val"), true) {
		return tableCaptionReference{}
	}
	var caption tableCaptionReference
	var err error
	if field := paragraph.child("fldSimple"); field != nil {
		if !isTableSequence(field.attr("instr")) || !supportedTableSequence(field.attr("instr")) {
			return tableCaptionReference{}
		}
		caption.first, caption.last = field, field
		caption.value = captionSequenceValue(field, data, supportedTableSequence)
		caption.label, err = captionLabel(paragraph, field)
	} else if field := localComplexFieldResult(paragraph, data); field != nil {
		if !isTableSequence(field.instruction) || !supportedTableSequence(field.instruction) {
			return tableCaptionReference{}
		}
		caption.first, caption.last, caption.value = field.runs[0], field.runs[len(field.runs)-1], field.text
		caption.label, err = complexCaptionLabel(paragraph, field)
	}
	if caption.value == nil || err != nil {
		return tableCaptionReference{}
	}
	caption.label = reviewText(caption.label, 1024)

	var begin, end *node
	for i, child := range paragraph.children {
		switch {
		case child.is("bookmarkStart") && i+1 < len(paragraph.children) && paragraph.children[i+1] == caption.first:
			begin = child
		case child.is("bookmarkEnd") && i > 0 && paragraph.children[i-1] == caption.last:
			end = child
		case child.is("bookmarkStart"), child.is("bookmarkEnd"):
			return tableCaptionReference{}
		}
	}
	if begin != nil || end != nil {
		if !localNumberCaptionBookmarkPair(begin, end, tableBookmarkPrefix) {
			return tableCaptionReference{}
		}
		caption.bookmark = begin
	}
	return caption
}

func bookmarkedTableNumber(index *bookmarkIndex, marker *node, data []byte) *node {
	if marker == nil || !strings.HasPrefix(marker.attr("name"), tableBookmarkPrefix) || !index.safeStart(marker) {
		return nil
	}
	caption := readTableCaptionReference(marker.parent, data)
	if caption.bookmark != marker {
		return nil
	}
	return caption.value
}

func tableCaptionReferences(root *node, ignored map[*node]bool) map[*node]tableCaptionReference {
	body := root.child("body")
	var index *bookmarkIndex
	references := map[*node]tableCaptionReference{}
	for i := 1; i < len(body.children); i++ {
		table := body.children[i]
		if !table.is("tbl") {
			continue
		}
		paragraph := body.children[i-1]
		if !whitespaceBetween(root.source, paragraph, table) {
			continue
		}
		caption := readTableCaptionReference(paragraph, root.source)
		if caption.value == nil {
			continue
		}
		if marker := caption.bookmark; marker != nil {
			if index == nil {
				bookmarks := readBookmarks(root)
				index = &bookmarks
			}
			if !index.safeStart(marker) {
				continue
			}
			ignored[marker] = true
			ignored[index.ends[marker.attr("id")][0]] = true
		}
		references[table] = caption
	}
	return references
}

func (p *documentPackage) insertTableReference(destination, table target, edit ReferenceEdit, index *bookmarkIndex) ([]replacement, error) {
	caption := table.tableCaptionReference
	if destination.kind != "replace_paragraphs" || destination.paragraph == nil || !destination.paragraph.parent.is("body") ||
		caption.value == nil || edit.NewBookmark != "" || edit.Bookmark != "" || edit.Text != "" ||
		edit.URL != "" || edit.DateFormat != "" {
		return nil, fmt.Errorf("DOCX table reference requires an editable body paragraph and a supported table caption")
	}
	var name string
	var edits []replacement
	if caption.bookmark != nil {
		if !index.safeStart(caption.bookmark) {
			return nil, fmt.Errorf("ambiguous DOCX table caption bookmark")
		}
		name = caption.bookmark.attr("name")
	} else {
		if index.highest >= 2147483647 {
			return nil, fmt.Errorf("DOCX table bookmark IDs exhausted")
		}
		id := strconv.Itoa(index.highest + 1)
		name = tableBookmarkPrefix + id
		if index.names[strings.ToLower(name)] != 0 ||
			tableCaptionReferenceExists(destination.paragraph.parent.parent, map[string]string{strings.ToLower(name): id}) {
			return nil, fmt.Errorf("DOCX table bookmark name is already used")
		}
		start := `<dwb:bookmarkStart xmlns:dwb="` + wordNS + `" dwb:id="` + id + `" dwb:name="` + name + `"/>`
		end := `<dwb:bookmarkEnd xmlns:dwb="` + wordNS + `" dwb:id="` + id + `"/>`
		edits = []replacement{{caption.first.start, caption.first.start, []byte(start)}, {caption.last.end, caption.last.end, []byte(end)}}
	}
	if err := p.checkTableReferencesOutsideBody(map[string]string{strings.ToLower(name): name}); err != nil {
		return nil, err
	}
	field := `<dwr:fldSimple xmlns:dwr="` + wordNS + `" dwr:instr="REF ` + name +
		` \h" dwr:dirty="true"><dwr:r>` + inlineXML(caption.value.text.String()) + `</dwr:r></dwr:fldSimple>`
	return append(edits, appendParagraphContent(p.document, destination.paragraph, field)), nil
}

func (p *documentPackage) renumberTableReferences(body *node, values []*node, at int) ([]replacement, error) {
	if !body.has("bookmarkStart") {
		return nil, nil
	}
	index := readBookmarks(body.parent)
	renumbered := map[string]string{}
	for i, value := range values {
		if value.start < at || value.text.String() == strconv.Itoa(i+2) {
			continue
		}
		caption := readTableCaptionReference(value.parent.parent.parent, p.document)
		if caption.value != value || caption.bookmark == nil {
			continue
		}
		if !index.safeStart(caption.bookmark) {
			return nil, fmt.Errorf("ambiguous DOCX table caption bookmark")
		}
		renumbered[strings.ToLower(caption.bookmark.attr("name"))] = strconv.Itoa(i + 2)
	}
	if len(renumbered) == 0 {
		return nil, nil
	}
	if err := p.checkTableReferencesOutsideBody(renumbered); err != nil {
		return nil, err
	}
	return captionReferenceNumberEdits(body.parent, p.document, renumbered)
}

func (p *documentPackage) checkTableReferencesOutsideBody(names map[string]string) error {
	for _, part := range p.parts {
		name := strings.ToLower(part.header.Name)
		if name == "word/document.xml" || !strings.HasSuffix(name, ".xml") {
			continue
		}
		root, err := parseXML(part.data)
		if err != nil {
			return err
		}
		if tableCaptionReferenceExists(root, names) {
			return fmt.Errorf("protected DOCX table caption reference outside body")
		}
		index := readBookmarks(root)
		for candidate := range names {
			if index.names[candidate] != 0 {
				return fmt.Errorf("DOCX table caption bookmark exists outside body")
			}
		}
	}
	return nil
}

func tableCaptionReferenceExists(root *node, names map[string]string) bool {
	if anyWordField(root, func(_ *node, code string) bool {
		fields := strings.Fields(code)
		return len(fields) >= 2 && names[strings.ToLower(strings.Trim(fields[1], `"`))] != ""
	}) {
		return true
	}
	var walk func(*node) bool
	walk = func(n *node) bool {
		if n.is("hyperlink") && names[strings.ToLower(n.attr("anchor"))] != "" {
			return true
		}
		for _, child := range n.children {
			if walk(child) {
				return true
			}
		}
		return false
	}
	return root.has("hyperlink") && walk(root)
}
