package docx

import (
	"fmt"
	"strconv"
	"strings"
)

const figureBookmarkPrefix = "FoloomFigure"

func isFigureBookmarkPair(start, end *node) bool {
	return localFigureBookmarkPair(start, end) && start.attr("name") == figureBookmarkPrefix+start.attr("id")
}

func localFigureBookmarkPair(start, end *node) bool {
	return localNumberCaptionBookmarkPair(start, end, figureBookmarkPrefix)
}

func localNumberCaptionBookmarkPair(start, end *node, prefix string) bool {
	if start == nil || end == nil || !start.is("bookmarkStart") || !end.is("bookmarkEnd") || len(start.children) != 0 || len(end.children) != 0 ||
		strings.TrimSpace(start.text.String()) != "" || strings.TrimSpace(end.text.String()) != "" {
		return false
	}
	id := start.attr("id")
	idNumber, err := strconv.ParseInt(id, 10, 32)
	suffix, named := strings.CutPrefix(start.attr("name"), prefix)
	number, nameErr := strconv.ParseInt(suffix, 10, 32)
	if err != nil || idNumber < 0 || end.attr("id") != id || !named || nameErr != nil ||
		number < 1 || strconv.FormatInt(number, 10) != suffix {
		return false
	}
	for _, marker := range []*node{start, end} {
		for _, attr := range marker.attrs {
			if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "id" &&
				(marker != start || attr.Name.Local != "name")) {
				return false
			}
		}
	}
	return true
}

// Writer may expand SEQ into separate runs and assign new marker IDs. Its
// cached number remains available for navigation without editing the field.
func writerCellFigureNumber(marker *node, data []byte) *node {
	p := marker.parent
	runs := tocParagraphRuns(p)
	if len(runs) != 9 || runs[1] != marker || !localFigureBookmarkPair(marker, runs[7]) ||
		strings.Contains(string(data[p.start:p.end]), "<!--") {
		return nil
	}
	prefix, code := singleFieldRun(runs[0], "t"), singleFieldRun(runs[3], "instrText")
	value, label := singleFieldRun(runs[5], "t"), singleFieldRun(runs[8], "t")
	if prefix == nil || code == nil || value == nil || label == nil ||
		prefix.text.String() != "그림 " || !strings.HasPrefix(label.text.String(), ". ") ||
		!supportedFigureSequence(code.text.String()) || !tocFieldMarker(runs[2], "begin") ||
		!tocFieldMarker(runs[4], "separate") || !tocFieldMarker(runs[6], "end") {
		return nil
	}
	for _, item := range []*node{prefix, code, value, label} {
		if !plainTextAttributes(item) {
			return nil
		}
	}
	number, err := strconv.ParseInt(value.text.String(), 10, 32)
	if err != nil || number < 1 {
		return nil
	}
	return value
}

func projectedCellFigureBookmarks(index *bookmarkIndex, data []byte) (map[*node]bool, map[*node]*node) {
	markers := map[*node]bool{}
	numbers := map[*node]*node{}
	for _, starts := range index.starts {
		if len(starts) != 1 {
			continue
		}
		start := starts[0]
		if !start.parent.is("p") || !start.parent.parent.is("tc") || pictureCaptionBody(start.parent) == nil ||
			!index.safeStart(start) {
			continue
		}
		value := bookmarkedFigureNumber(index, start, data)
		if value == nil {
			value = writerCellFigureNumber(start, data)
		}
		if value != nil {
			numbers[start] = value
			markers[start] = true
			markers[index.ends[start.attr("id")][0]] = true
		}
	}
	return markers, numbers
}

func bookmarkedFigureNumber(index *bookmarkIndex, marker *node, data []byte) *node {
	if marker == nil || !marker.parent.is("p") || pictureCaptionBody(marker.parent) == nil || !index.safeStart(marker) {
		return nil
	}
	if marker.parent.parent.is("tc") {
		caption := readFigureCaption(marker.parent, data)
		if caption.bookmark != marker {
			return nil
		}
		return caption.number
	}
	children := marker.parent.children
	for i, child := range children {
		if child == marker && i+2 < len(children) && isFigureBookmarkPair(marker, children[i+2]) {
			return captionSequenceValue(children[i+1], data, supportedFigureSequence)
		}
	}
	return nil
}

func figureNumberBookmark(field *node) *node {
	children := field.parent.children
	for i, child := range children {
		if child == field && i > 0 && i+1 < len(children) && isFigureBookmarkPair(children[i-1], children[i+1]) {
			return children[i-1]
		}
	}
	return nil
}

func displayedBookmarkText(index *bookmarkIndex, marker *node, data []byte) string {
	if number := bookmarkedFigureNumber(index, marker, data); number != nil {
		return number.text.String()
	}
	if number := bookmarkedTableNumber(index, marker, data); number != nil {
		return number.text.String()
	}
	return bookmarkedPlainText(index, marker)
}

func (p *documentPackage) insertFigureReference(destination, picture target, edit ReferenceEdit, index *bookmarkIndex) ([]replacement, error) {
	if destination.kind != "replace_paragraphs" || destination.paragraph == nil || !destination.paragraph.parent.is("body") ||
		edit.FigureID == "" || edit.NewBookmark != "" || edit.Bookmark != "" || edit.Text != "" || edit.URL != "" {
		return nil, fmt.Errorf("DOCX figure reference requires an editable body paragraph and a current picture")
	}
	if picture.kind != "picture" || picture.run == nil ||
		(!picture.paragraph.parent.is("body") && !picture.pictureCellCaption) {
		return nil, fmt.Errorf("DOCX figure reference requires an inline picture")
	}
	info, relation := inlinePictureInfo(picture.run)
	if info == nil {
		return nil, fmt.Errorf("DOCX figure reference requires an inline picture")
	}
	if _, _, err := imageConfig(p.partData(p.picturePartMap()[relation], nil), maxImageReadBytes); err != nil {
		return nil, err
	}
	next, eligible := captionFollowingPicture(picture)
	if !eligible {
		return nil, fmt.Errorf("DOCX figure reference requires an adjacent numbered caption")
	}
	caption := readFigureCaption(next, p.document)
	if _, err := documentFigureFields(pictureCaptionBody(picture.paragraph)); err != nil {
		return nil, err
	}
	if caption.number == nil {
		return nil, fmt.Errorf("DOCX figure reference requires a supported numbered caption")
	}
	var name string
	var edits []replacement
	if caption.bookmark != nil {
		if bookmarkedFigureNumber(index, caption.bookmark, p.document) == nil {
			return nil, fmt.Errorf("ambiguous DOCX picture caption bookmark")
		}
		name = caption.bookmark.attr("name")
	} else {
		if index.highest >= 2147483647 {
			return nil, fmt.Errorf("DOCX figure bookmarks exhausted")
		}
		id := strconv.Itoa(index.highest + 1)
		name = figureBookmarkPrefix + id
		if index.names[strings.ToLower(name)] != 0 {
			return nil, fmt.Errorf("DOCX figure bookmark name is already used")
		}
		field := caption.number.parent.parent
		start := `<dwb:bookmarkStart xmlns:dwb="` + wordNS + `" dwb:id="` + id + `" dwb:name="` + name + `"/>`
		end := `<dwb:bookmarkEnd xmlns:dwb="` + wordNS + `" dwb:id="` + id + `"/>`
		edits = append(edits, replacement{field.start, field.start, []byte(start)}, replacement{field.end, field.end, []byte(end)})
	}
	field := `<dwr:fldSimple xmlns:dwr="` + wordNS + `" dwr:instr="REF ` + name +
		` \h" dwr:dirty="true"><dwr:r>` + inlineXML(caption.number.text.String()) + `</dwr:r></dwr:fldSimple>`
	return append(edits, appendParagraphContent(p.document, destination.paragraph, field)), nil
}

func figureReferenceNumberEdits(body *node, data []byte, values []*node, at int) ([]replacement, error) {
	if !body.has("bookmarkStart") {
		return nil, nil
	}
	index := readBookmarks(body.parent)
	renumbered := map[string]string{}
	for i, value := range values {
		if value.start < at {
			continue
		}
		if bookmark := figureNumberBookmark(value.parent.parent); bookmark != nil {
			if !index.safeStart(bookmark) {
				return nil, fmt.Errorf("ambiguous DOCX picture caption bookmark")
			}
			renumbered[strings.ToLower(bookmark.attr("name"))] = strconv.Itoa(i + 2)
		}
	}
	return captionReferenceNumberEdits(body, data, renumbered)
}

func captionReferenceNumberEdits(root *node, data []byte, renumbered map[string]string) ([]replacement, error) {
	if len(renumbered) == 0 {
		return nil, nil
	}
	var edits []replacement
	var walk func(*node) error
	walk = func(n *node) error {
		if n.is("fldSimple") {
			instruction := strings.Fields(n.attr("instr"))
			if len(instruction) >= 2 && strings.EqualFold(instruction[0], "REF") {
				if desired := renumbered[strings.ToLower(strings.Trim(instruction[1], `"`))]; desired != "" {
					kind, _, _ := bookmarkFieldTarget(n)
					if kind != "REF" || !canRefreshBookmarkReference(n, data) {
						return fmt.Errorf("protected DOCX caption reference")
					}
					cache := n.children[0].child("t")
					if cache.text.String() != desired {
						edit, err := replaceTextNode(data, cache, desired)
						if err != nil {
							return err
						}
						edits = append(edits, edit)
					}
				}
			}
		}
		for _, child := range n.children {
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	err := walk(root)
	return edits, err
}

// Only a validated bookmark that closes around the figure field travels with its caption.
func figureBookmarkMarkers(root *node) map[*node]bool {
	body := root.child("body")
	if !body.has("bookmarkStart") {
		return nil
	}
	index := readBookmarks(root)
	ignored := map[*node]bool{}
	var scan func(*node)
	scan = func(n *node) {
		if n.is("p") {
			caption := readFigureCaption(n, root.source)
			if caption.bookmark != nil && index.safeStart(caption.bookmark) {
				ignored[caption.bookmark] = true
				ignored[index.ends[caption.bookmark.attr("id")][0]] = true
			}
			return
		}
		for _, child := range n.children {
			scan(child)
		}
	}
	scan(body)
	return ignored
}
