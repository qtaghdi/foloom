package docx

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var writerTOCBookmark = regexp.MustCompile(`(?i)^__RefHeading___Toc[0-9]+_[0-9]+$`)

var nativeTOCBookmark = regexp.MustCompile(`(?i)^(_Toc[0-9]+|__RefHeading__[A-Za-z0-9_]+)$`)

type paginatedTOCEntry struct {
	label, page *node
	anchor      string
}

type paginatedTOC struct {
	title   string
	entries []paginatedTOCEntry
}

func paginatedTOCInstruction(code string) bool {
	sawOutline, sawLink := false, false
	fields := strings.Fields(strings.ToUpper(code))
	if len(fields) == 0 || fields[0] != "TOC" {
		return false
	}
	seen := map[string]bool{}
	for i := 1; i < len(fields); i++ {
		flag := fields[i]
		if seen[flag] {
			return false
		}
		seen[flag] = true
		switch flag {
		case `\O`:
			if i+1 >= len(fields) || fields[i+1] != `"1-3"` {
				return false
			}
			i++
			sawOutline = true
		case `\H`:
			sawLink = true
		case `\U`, `\Z`, `\F`:
		default:
			return false
		}
	}
	return sawOutline && sawLink
}

func tocFieldMarker(run *node, role string) bool {
	marker := singleFieldRun(run, "fldChar")
	if marker == nil || marker.attr("fldCharType") != role || strings.TrimSpace(marker.text.String()) != "" {
		return false
	}
	for _, attr := range marker.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS ||
			attr.Name.Local != "fldCharType" && !(attr.Name.Local == "dirty" && role == "begin")) {
			return false
		}
	}
	return true
}

func tocParagraphRuns(paragraph *node) []*node {
	if !paragraph.is("p") || strings.TrimSpace(paragraph.text.String()) != "" ||
		paragraph.has("pPrChange") || paragraph.has("rPrChange") || paragraph.has("sectPr") {
		return nil
	}
	runs := paragraph.children
	if len(runs) > 0 && runs[0].is("pPr") {
		runs = runs[1:]
	}
	return runs
}

func tocTextItem(item *node, kind string) bool {
	return item.is(kind) && len(item.children) == 0 && plainTextAttributes(item)
}

func tocPageResult(items []*node, anchor string) *node {
	if len(items) == 1 && tocTextItem(items[0], "t") && items[0].text.Len() != 0 {
		return items[0]
	}
	// Word can store the page as a complex PAGEREF nested in the entry link.
	// Preserve the instruction and result while refreshing only the label.
	if len(items) < 5 || len(items) > 20 ||
		!tocFieldMarker(items[0].parent, "begin") ||
		!tocFieldMarker(items[len(items)-3].parent, "separate") ||
		!tocFieldMarker(items[len(items)-1].parent, "end") {
		return nil
	}
	result := singleFieldRun(items[len(items)-2].parent, "t")
	if result == nil || !plainTextAttributes(result) || result.text.Len() == 0 {
		return nil
	}
	var code strings.Builder
	for _, item := range items[1 : len(items)-3] {
		if singleFieldRun(item.parent, "instrText") != item || !plainTextAttributes(item) ||
			code.Len()+item.text.Len() > 1024 {
			return nil
		}
		code.WriteString(item.text.String())
	}
	fields := strings.Fields(strings.ToUpper(code.String()))
	if len(fields) < 2 || fields[0] != "PAGEREF" || !strings.EqualFold(fields[1], anchor) {
		return nil
	}
	switches := fields[2:]
	if len(switches) > 0 && switches[0] == `\H` {
		switches = switches[1:]
	}
	if len(switches) == 0 || len(switches) == 2 && switches[0] == `\*` && switches[1] == "MERGEFORMAT" {
		return result
	}
	return nil
}

func nativeTOCEntry(link *node) (paginatedTOCEntry, bool) {
	var entry paginatedTOCEntry
	if !link.is("hyperlink") || strings.TrimSpace(link.text.String()) != "" {
		return entry, false
	}
	entry.anchor = link.attr("anchor")
	if len(entry.anchor) > 128 || !validBookmarkTarget(entry.anchor) && !nativeTOCBookmark.MatchString(entry.anchor) {
		return entry, false
	}
	for _, attr := range link.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS ||
			attr.Name.Local != "anchor" && attr.Name.Local != "history" &&
				!(attr.Name.Local == "tooltip" && writerTOCBookmark.MatchString(entry.anchor))) {
			return entry, false
		}
	}
	var items []*node
	for _, run := range link.children {
		if !run.is("r") || strings.TrimSpace(run.text.String()) != "" {
			return entry, false
		}
		children := run.children
		if len(children) > 0 && children[0].is("rPr") {
			children = children[1:]
		}
		items = append(items, children...)
	}
	if len(items) < 3 || !tocTextItem(items[0], "t") || items[0].text.Len() == 0 ||
		!tocTextItem(items[1], "tab") || strings.TrimSpace(items[1].text.String()) != "" {
		return entry, false
	}
	entry.label, entry.page = items[0], tocPageResult(items[2:], entry.anchor)
	return entry, entry.page != nil
}

func paginatedTOCProperties(properties *node) bool {
	if len(properties.children) == 1 {
		return properties.children[0].is("docPartObj")
	}
	if len(properties.children) != 2 || countChild(properties, "id") != 1 {
		return false
	}
	id := properties.child("id")
	if len(id.children) != 0 || strings.TrimSpace(id.text.String()) != "" {
		return false
	}
	for _, attr := range id.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "val") {
			return false
		}
	}
	_, err := strconv.ParseInt(id.attr("val"), 10, 32)
	return err == nil
}

// Refresh labels by their bookmark while keeping the linked paragraphs,
// field instructions and cached page numbers in their native structure.
func linkedPaginatedTOC(control *node) *paginatedTOC {
	contents := control.child("sdtContent")
	if !isTOCGallery(control) || !control.parent.is("body") || !control.parent.parent.is("document") ||
		len(control.children) != 2 || !paginatedTOCProperties(control.child("sdtPr")) ||
		contents == nil || len(contents.children) < 2 || len(contents.children) > 513 ||
		strings.Contains(string(control.parent.parent.source[control.start:control.end]), "<!--") {
		return nil
	}
	paragraphs := contents.children
	toc := &paginatedTOC{}
	first := tocParagraphRuns(paragraphs[0])
	if len(first) == 1 {
		title := singleFieldRun(first[0], "t")
		if title == nil || !plainTextAttributes(title) {
			return nil
		}
		toc.title = title.text.String()
		paragraphs = paragraphs[1:]
	}
	last := tocParagraphRuns(paragraphs[len(paragraphs)-1])
	separateEnd := len(last) == 1 && tocFieldMarker(last[0], "end")
	if separateEnd {
		paragraphs = paragraphs[:len(paragraphs)-1]
	}
	if len(paragraphs) == 0 {
		return nil
	}
	for i, paragraph := range paragraphs {
		runs := tocParagraphRuns(paragraph)
		if i == 0 {
			if len(runs) < 4 || !tocFieldMarker(runs[0], "begin") {
				return nil
			}
			var code strings.Builder
			for len(runs) > 1 {
				part := singleFieldRun(runs[1], "instrText")
				if part == nil {
					break
				}
				if !plainTextAttributes(part) || code.Len()+part.text.Len() > 1024 {
					return nil
				}
				code.WriteString(part.text.String())
				runs = runs[1:]
			}
			if len(runs) < 3 || !tocFieldMarker(runs[1], "separate") || !paginatedTOCInstruction(code.String()) {
				return nil
			}
			runs = runs[2:]
		}
		if i == len(paragraphs)-1 && !separateEnd {
			if len(runs) != 2 || !tocFieldMarker(runs[1], "end") {
				return nil
			}
			runs = runs[:1]
		}
		if len(runs) != 1 {
			return nil
		}
		entry, safe := nativeTOCEntry(runs[0])
		if !safe {
			return nil
		}
		toc.entries = append(toc.entries, entry)
	}
	return toc
}

func (toc *paginatedTOC) text() string {
	labels := make([]string, 0, len(toc.entries)+1)
	if toc.title != "" {
		labels = append(labels, toc.title)
	}
	for _, entry := range toc.entries {
		labels = append(labels, entry.label.text.String()+"\t"+entry.page.text.String())
	}
	return strings.Join(labels, "\n")
}

type tocBookmarkRange struct {
	start, end    *node
	label         string
	checked       bool
	writerHeading bool
}

func paginatedTOCBookmarks(body *node, bookmarks *bookmarkIndex, styles previewStyles) map[string]tocBookmarkRange {
	ranges := make(map[string]tocBookmarkRange)
	for id, matches := range bookmarks.starts {
		ends := bookmarks.ends[id]
		if id == "" || len(matches) != 1 || len(ends) != 1 {
			continue
		}
		start := matches[0]
		name := strings.ToLower(start.attr("name"))
		// Write targets and bookmark indices can come from separate parses of
		// the same document part. The body offset identifies the actual story.
		if bookmarks.names[name] == 1 && start.parent.is("p") &&
			start.parent.parent.is("body") && start.parent.parent.start == body.start &&
			start.parent == ends[0].parent && start.start < ends[0].start {
			ranges[name] = tocBookmarkRange{
				start: start, end: ends[0],
				writerHeading: writerTOCBookmark.MatchString(name) && writerTOCHeading(start.parent, styles),
			}
		}
	}
	return ranges
}

func writerTOCHeading(paragraph *node, styles previewStyles) bool {
	props := paragraph.child("pPr")
	level := paragraphOutlineLevel(props)
	if level == nil {
		styleID := props.child("pStyle").attr("val")
		if style := styles.byID[styleID]; style == nil || style.attr("type") != "paragraph" {
			styleID = styles.paragraph
		}
		for _, style := range styles.chain(styleID, "paragraph") {
			level = paragraphOutlineLevel(style.child("pPr"))
			if level != nil {
				break
			}
		}
	}
	return level != nil && *level <= 2
}

// Writer's generated hyperlink targets are zero-width bookmarks at the
// beginning of the heading. Other bookmarks in that paragraph can overlap
// them. Resolve the heading without editing or moving any marker.
func writerTOCAnchorText(end *node) string {
	var runs []*node
	for _, child := range tocParagraphRuns(end.parent) {
		switch {
		case child.is("bookmarkStart"):
			if len(child.children) != 0 || strings.TrimSpace(child.text.String()) != "" || !mergeAttributes(child, "id", "name") {
				return ""
			}
		case child.is("bookmarkEnd"):
			if len(child.children) != 0 || strings.TrimSpace(child.text.String()) != "" || !mergeAttributes(child, "id") {
				return ""
			}
		case child.is("r") && child.start > end.start:
			runs = append(runs, child)
		default:
			return ""
		}
	}
	_, text := plainTextRunNodes(runs)
	return text
}

func tocBookmarkLabel(ranges map[string]tocBookmarkRange, anchor string) string {
	key := strings.ToLower(anchor)
	target, ok := ranges[key]
	if !ok {
		return ""
	}
	if !target.checked {
		text := plainBookmarkRangeText(target.start, target.end)
		if text == "" && target.writerHeading {
			text = writerTOCAnchorText(target.end)
		}
		label := strings.Join(strings.Fields(text), " ")
		if validInlineText(label) {
			target.label = label
		}
		target.checked = true
		ranges[key] = target
	}
	return target.label
}

func (toc *paginatedTOC) canRefresh(ranges map[string]tocBookmarkRange) bool {
	for _, entry := range toc.entries {
		if tocBookmarkLabel(ranges, entry.anchor) == "" {
			return false
		}
	}
	return true
}

func (toc *paginatedTOC) updates(ranges map[string]tocBookmarkRange) ([]replacement, error) {
	var edits []replacement
	for _, entry := range toc.entries {
		text := tocBookmarkLabel(ranges, entry.anchor)
		if text == "" {
			return nil, fmt.Errorf("DOCX table of contents entry requires a unique plain text bookmark")
		}
		if entry.label.text.String() == text {
			continue
		}
		// Normalization removes boundary whitespace, so the existing text
		// element and any declared whitespace policy can stay intact.
		edits = append(edits, replacement{
			start: entry.label.inner, end: entry.label.endStart, data: []byte(escapeText(text)),
		})
	}
	return edits, nil
}
