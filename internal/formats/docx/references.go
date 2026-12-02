package docx

import (
	"bytes"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var bookmarkName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,39}$`)
var importedReferenceBookmark = regexp.MustCompile(`(?i)^_Ref[0-9]{1,36}$`)

func validBookmarkTarget(name string) bool {
	return bookmarkName.MatchString(name) || importedReferenceBookmark.MatchString(name)
}

type ReferenceEdit struct {
	FigureID    string `json:"figureId,omitempty" jsonschema:"Current inline picture run ID for insert_figure_ref"`
	TableID     string `json:"tableId,omitempty" jsonschema:"Current body table ID with tableCaptionReference for insert_table_ref"`
	Action      string `json:"action" jsonschema:"insert_link, insert_bookmark, insert_bookmark_ref, refresh_bookmark_ref, insert_bookmark_page_ref, insert_bookmark_number_ref, insert_figure_ref, insert_table_ref, insert_toc, update_toc, insert_date_field, refresh_date_field, insert_figure_list, insert_table_list, update_caption_list, insert_footnote, insert_endnote, set_footnote_text, set_endnote_text, delete_footnote, delete_endnote, rename_bookmark, delete_bookmark, set_link_url, set_link_bookmark, or unlink"`
	Text        string `json:"text,omitempty"`
	URL         string `json:"url,omitempty"`
	Bookmark    string `json:"bookmark,omitempty"`
	DateFormat  string `json:"dateFormat,omitempty" jsonschema:"Display format for insert_date_field: yyyy-MM-dd (default), yyyy.MM.dd, or MM/dd/yyyy"`
	NewBookmark string `json:"newBookmark,omitempty"`
}

type BookmarkInfo struct {
	Figure          bool   `json:"figure,omitempty"`
	Table           bool   `json:"table,omitempty"`
	NumberReference bool   `json:"numberReference,omitempty"`
	PageReference   bool   `json:"pageReference,omitempty"`
	TextReference   bool   `json:"textReference,omitempty"`
	Name            string `json:"name"`
	ParagraphID     string `json:"paragraphId"`
	RenameEditable  bool   `json:"renameEditable,omitempty"`
}

type LinkInfo struct {
	MissingTarget    bool   `json:"missingTarget,omitempty"`
	PlainReference   bool   `json:"plainReference,omitempty"`
	RefreshNeeded    bool   `json:"refreshNeeded,omitempty"`
	BookmarkEditable bool   `json:"bookmarkEditable,omitempty"`
	PageReference    bool   `json:"pageReference,omitempty"`
	Field            bool   `json:"field,omitempty"`
	URL              string `json:"url,omitempty"`
	Bookmark         string `json:"bookmark,omitempty"`
}

type bookmarkIndex struct {
	names   map[string]int
	starts  map[string][]*node
	ends    map[string][]*node
	highest int
}

func readBookmarks(root *node) bookmarkIndex {
	index := bookmarkIndex{names: map[string]int{}, starts: map[string][]*node{}, ends: map[string][]*node{}}
	var walk func(*node)
	walk = func(n *node) {
		if n.is("bookmarkStart") || n.is("bookmarkEnd") {
			id := attribute(n, wordNS, "id")
			if number, err := strconv.Atoi(id); err == nil && number > index.highest {
				index.highest = number
			}
			if n.is("bookmarkStart") {
				index.starts[id] = append(index.starts[id], n)
				index.names[strings.ToLower(attribute(n, wordNS, "name"))]++
			} else {
				index.ends[id] = append(index.ends[id], n)
			}
		}
		for _, child := range n.children {
			walk(child)
		}
	}
	walk(root)
	return index
}

func (index bookmarkIndex) safeStart(n *node) bool {
	id, name := attribute(n, wordNS, "id"), attribute(n, wordNS, "name")
	start, end := index.starts[id], index.ends[id]
	return id != "" && validBookmarkTarget(name) && index.names[strings.ToLower(name)] == 1 && len(start) == 1 && len(end) == 1 && n.start < end[0].start
}

func safeLink(raw string) bool {
	if len(raw) == 0 || len(raw) > 2048 || strings.ContainsAny(raw, "\\\t\r\n\x00 ") {
		return false
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	u, err := url.Parse(raw)
	return err == nil && u != nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && u.Opaque == ""
}

func (p *documentPackage) addHyperlink(raw string, changes map[string][]byte) (string, error) {
	rels := p.partData(documentRelationships, changes)
	if len(rels) == 0 {
		rels = []byte(`<Relationships xmlns="` + packageRelNS + `"></Relationships>`)
	}
	root, err := parseXML(rels)
	if err != nil {
		return "", err
	}
	used := map[string]bool{}
	for _, rel := range root.children {
		used[attribute(rel, "", "Id")] = true
	}
	id := "rIdFoloomLink"
	for i := 1; used[id]; i++ {
		id = "rIdFoloomLink" + strconv.Itoa(i)
	}
	xml := `<Relationship xmlns="` + packageRelNS + `" Id="` + id + `" Type="` + officeRelNS + `/hyperlink" Target="` + escapeText(raw) + `" TargetMode="External"/>`
	rels, err = appendXMLChild(rels, xml)
	if err != nil {
		return "", err
	}
	changes[documentRelationships] = rels
	return id, nil
}

func (p *documentPackage) referenceEdits(data []byte, t target, edit ReferenceEdit, bookmarks *bookmarkIndex, changes map[string][]byte) ([]replacement, error) {
	if edit.DateFormat != "" && edit.Action != "insert_date_field" {
		return nil, fmt.Errorf("unexpected DOCX date field format")
	}
	if edit.Action == "rename_bookmark" || edit.Action == "delete_bookmark" {
		return p.editBookmark(data, t, edit, bookmarks)
	}
	if edit.NewBookmark != "" {
		return nil, fmt.Errorf("unexpected DOCX bookmark name")
	}
	if edit.Action == "set_link_url" {
		return p.changeWebLink(data, t, edit, changes)
	}
	if edit.Action == "set_link_bookmark" {
		return changeBookmarkLink(data, t, edit, bookmarks)
	}
	if edit.Action == "unlink" {
		return unlinkReference(data, t, edit)
	}
	if edit.Action == "set_footnote_text" {
		return nil, p.changeFootnote(t, edit, changes)
	}
	if edit.Action == "set_endnote_text" {
		return nil, p.changeEndnote(t, edit, changes)
	}
	if edit.Action == "delete_footnote" || edit.Action == "delete_endnote" {
		return p.deleteNote(strings.TrimPrefix(edit.Action, "delete_"), t, edit, changes)
	}
	if edit.Action == "refresh_bookmark_ref" {
		if edit.URL != "" || edit.Text != "" || edit.Bookmark != "" {
			return nil, fmt.Errorf("unexpected DOCX bookmark field data")
		}
		return refreshBookmarkReference(data, t, bookmarks)
	}
	if edit.Action == "update_caption_list" {
		if edit.URL != "" || edit.Text != "" || edit.Bookmark != "" {
			return nil, fmt.Errorf("unexpected DOCX caption list fields")
		}
		return p.updateCaptionList(t)
	}
	if edit.Action == "refresh_date_field" {
		if edit.URL != "" || edit.Text != "" || edit.Bookmark != "" {
			return nil, fmt.Errorf("unexpected DOCX date field data")
		}
		return refreshDateField(data, t, time.Now())
	}
	if edit.Action == "update_toc" {
		if edit.URL != "" || edit.Text != "" || edit.Bookmark != "" {
			return nil, fmt.Errorf("unexpected DOCX table of contents fields")
		}
		return p.updateTableOfContents(t, bookmarks)
	}
	paragraph := t.paragraph
	if t.kind != "replace_paragraphs" || paragraph == nil || !paragraph.parent.is("body") {
		return nil, fmt.Errorf("DOCX reference requires an editable body paragraph")
	}
	appendRun := func(raw string) []replacement {
		if strings.HasSuffix(string(data[paragraph.start:paragraph.inner]), "/>") {
			open, close := scopedOpening(paragraph, data, false)
			return []replacement{{paragraph.start, paragraph.end, []byte(open + raw + close)}}
		}
		return []replacement{{paragraph.endStart, paragraph.endStart, []byte(raw)}}
	}
	switch edit.Action {
	case "insert_footnote", "insert_endnote":
		if edit.URL != "" || edit.Bookmark != "" {
			return nil, fmt.Errorf("unexpected DOCX note fields")
		}
		marker, err := p.appendNote(strings.TrimPrefix(edit.Action, "insert_"), paragraph, edit.Text, changes)
		if err != nil {
			return nil, err
		}
		return appendRun(marker), nil
	case "insert_figure_list", "insert_table_list":
		if edit.URL != "" || edit.Text != "" || edit.Bookmark != "" {
			return nil, fmt.Errorf("unexpected DOCX caption list fields")
		}
		if edit.Action == "insert_figure_list" {
			return insertCaptionList(paragraph, "Figure", figureListInstruction)
		}
		return insertCaptionList(paragraph, "Table", tableListInstruction)
	case "insert_date_field":
		if edit.URL != "" || edit.Text != "" || edit.Bookmark != "" {
			return nil, fmt.Errorf("unexpected DOCX date field data")
		}
		field, err := dateFieldXML(time.Now(), edit.DateFormat)
		if err != nil {
			return nil, err
		}
		return appendRun(field), nil
	case "insert_toc":
		if edit.URL != "" || edit.Text != "" || edit.Bookmark != "" {
			return nil, fmt.Errorf("unexpected DOCX table of contents fields")
		}
		return p.insertTableOfContents(paragraph)
	case "insert_bookmark_ref", "insert_bookmark_page_ref", "insert_bookmark_number_ref":
		if edit.URL != "" || edit.Text != "" {
			return nil, fmt.Errorf("unexpected DOCX bookmark field data")
		}
		number := ""
		if edit.Action == "insert_bookmark_number_ref" {
			var err error
			number, err = p.bookmarkNumberText(paragraph.parent.parent, bookmarks, edit.Bookmark)
			if err != nil {
				return nil, err
			}
		}
		field, err := bookmarkFieldXML(bookmarks, edit.Bookmark, edit.Action, number)
		if err != nil {
			return nil, err
		}
		return appendRun(field), nil
	case "insert_bookmark":
		key := strings.ToLower(edit.Bookmark)
		if edit.Text != "" || edit.URL != "" || !bookmarkName.MatchString(edit.Bookmark) || bookmarks.names[key] != 0 || bookmarks.highest >= 2147483647 {
			return nil, fmt.Errorf("invalid or duplicate DOCX bookmark")
		}
		bookmarks.highest++
		id := strconv.Itoa(bookmarks.highest)
		bookmarks.names[key] = 1
		open := `<dwb:bookmarkStart xmlns:dwb="` + wordNS + `" dwb:id="` + id + `" dwb:name="` + edit.Bookmark + `"/>`
		close := `<dwb:bookmarkEnd xmlns:dwb="` + wordNS + `" dwb:id="` + id + `"/>`
		return appendRun(open + close), nil
	case "insert_link":
		if !validText(edit.Text) || len(edit.Text) > 4096 || strings.TrimSpace(edit.Text) == "" || (edit.URL == "") == (edit.Bookmark == "") {
			return nil, fmt.Errorf("invalid DOCX link text or target")
		}
		property := ""
		if edit.URL != "" {
			if !safeLink(edit.URL) {
				return nil, fmt.Errorf("unsupported DOCX link URL")
			}
			id, err := p.addHyperlink(edit.URL, changes)
			if err != nil {
				return nil, err
			}
			property = ` r:id="` + id + `"`
		} else {
			if !validBookmarkTarget(edit.Bookmark) || !bookmarks.hasTarget(edit.Bookmark) {
				return nil, fmt.Errorf("DOCX link destination does not exist")
			}
			property = ` dwb:anchor="` + edit.Bookmark + `"`
		}
		return appendRun(`<dwb:hyperlink xmlns:dwb="` + wordNS + `" xmlns:r="` + officeRelNS + `"` + property + `><dwb:r><dwb:rPr><dwb:color dwb:val="0563C1"/><dwb:u dwb:val="single"/></dwb:rPr><dwb:t xml:space="preserve">` + escapeText(edit.Text) + `</dwb:t></dwb:r></dwb:hyperlink>`), nil
	default:
		return nil, fmt.Errorf("unsupported DOCX reference action")
	}
}

func (p *documentPackage) changeWebLink(data []byte, target target, edit ReferenceEdit, changes map[string][]byte) ([]replacement, error) {
	link := target.node
	if target.kind != "hyperlink" || link == nil || !link.parent.is("p") || edit.Text != "" || edit.Bookmark != "" ||
		attribute(link, officeRelNS, "id") == "" || attribute(link, wordNS, "anchor") != "" || !safeLink(edit.URL) {
		return nil, fmt.Errorf("invalid DOCX web link update")
	}
	if protectedLink(link) {
		return nil, fmt.Errorf("protected DOCX web link cannot be changed")
	}

	if len(link.children) == 0 {
		return nil, fmt.Errorf("DOCX web link has no displayed content")
	}
	relationship, err := p.addHyperlink(edit.URL, changes)
	if err != nil {
		return nil, err
	}
	opening, _ := scopedOpening(link, data, false)
	opening, err = patchOpeningAttributes(opening, officeRelNS, map[string]string{"id": relationship}, nil)
	if err != nil {
		return nil, err
	}
	return []replacement{{start: link.start, end: link.inner, data: []byte(opening)}}, nil
}

func protectedLink(link *node) bool {
	for _, name := range []string{"fldChar", "instrText", "fldSimple", "ins", "del", "moveFrom", "moveTo", "sdt", "rPrChange", "pPrChange"} {
		if link.parent.has(name) {
			return true
		}
	}
	for parent := link.parent; parent != nil; parent = parent.parent {
		if parent.is("ins") || parent.is("del") || parent.is("moveFrom") || parent.is("moveTo") || parent.is("sdt") {
			return true
		}
	}
	return false
}

func unlinkReference(data []byte, target target, edit ReferenceEdit) ([]replacement, error) {
	link := target.node
	if target.kind != "hyperlink" || link == nil || !link.parent.is("p") ||
		edit.Text != "" || edit.URL != "" || edit.Bookmark != "" ||
		len(link.children) == 0 || strings.TrimSpace(link.text.String()) != "" {
		return nil, fmt.Errorf("invalid DOCX link removal")
	}
	if protectedLink(link) {
		return nil, fmt.Errorf("protected DOCX link cannot be removed")
	}
	for _, a := range link.attrs {
		if isNamespaceAttribute(a) || a.Name.Space == officeRelNS && a.Name.Local == "id" {
			continue
		}
		switch a.Name.Local {
		case "anchor", "history", "tooltip", "tgtFrame", "docLocation":
			if a.Name.Space == wordNS {
				continue
			}
		}
		return nil, fmt.Errorf("protected DOCX link metadata")
	}
	var out strings.Builder
	start := link.inner
	for _, run := range link.children {
		if !plainHyperlinkRun(run) || strings.HasSuffix(string(data[run.start:run.inner]), "/>") {
			return nil, fmt.Errorf("DOCX link has protected content")
		}
		// Runs can inherit prefixes defined on the hyperlink being removed.
		open, close := scopedOpening(run, data, false)
		out.Write(data[start:run.start])
		out.WriteString(open)
		out.Write(data[run.inner:run.endStart])
		out.WriteString(close)
		start = run.end
	}
	out.Write(data[start:link.endStart])
	return []replacement{{start: link.start, end: link.end, data: []byte(out.String())}}, nil
}

func (index bookmarkIndex) hasTarget(name string) bool {
	for _, starts := range index.starts {
		if len(starts) == 1 && attribute(starts[0], wordNS, "name") == name && index.safeStart(starts[0]) {
			return true
		}
	}
	return false
}

func (p *documentPackage) projectReferences(root *node, blocks []Block, targets map[string]target, numbering numberingCatalog) []BookmarkInfo {
	bookmarks := []BookmarkInfo{}
	if !bytes.Contains(p.document, []byte("hyperlink")) && !bytes.Contains(p.document, []byte("bookmarkStart")) {
		return bookmarks
	}
	index := readBookmarks(root)
	captionMarkers, cellFigureNumbers := projectedCellFigureBookmarks(&index, p.document)
	names := map[string]string{}
	referenceTexts := map[string]string{}
	numberTexts := map[string]string{}
	blockIndex := 0
	for _, child := range root.child("body").children {
		if !isProjectedBodyBlock(child) {
			continue
		}
		block := &blocks[blockIndex]
		blockIndex++
		if block.Paragraph == nil {
			if len(cellFigureNumbers) == 0 {
				continue
			}
			if grid, ok := simpleTableExceptCaptionBookmarks(child, captionMarkers); ok {
				for rowIndex, row := range grid.cells {
					for cellIndex, cell := range row {
						paragraphIndex := 0
						for _, paragraph := range cell.children {
							if !paragraph.is("p") {
								continue
							}
							view := block.Rows[rowIndex].Cells[cellIndex].Paragraphs[paragraphIndex]
							paragraphIndex++
							for _, marker := range paragraph.children {
								number := cellFigureNumbers[marker]
								if number == nil || len(bookmarks) >= 500 {
									continue
								}
								name := marker.attr("name")
								key := strings.ToLower(name)
								names[key] = name
								referenceTexts[key] = number.text.String()
								bookmarks = append(bookmarks, BookmarkInfo{Name: name, ParagraphID: view.ID, Figure: true})
							}
						}
					}
				}
			}
			continue
		}
		for _, marker := range child.children {
			if len(bookmarks) >= 500 {
				break
			}
			if marker.is("bookmarkStart") && index.safeStart(marker) {
				name := attribute(marker, wordNS, "name")
				key := strings.ToLower(name)
				names[key] = name
				figureNumber := bookmarkedFigureNumber(&index, marker, p.document)
				if figureNumber == nil {
					figureNumber = writerFigureBookmarkNumber(marker, p.document)
				}
				figure := figureNumber != nil
				tableNumber := bookmarkedTableNumber(&index, marker, p.document)
				table := tableNumber != nil
				var text string
				if figure {
					text = figureNumber.text.String()
				} else if table {
					text = tableNumber.text.String()
				} else {
					text = bookmarkedPlainText(&index, marker)
				}
				if text != "" {
					referenceTexts[key] = text
				}
				number := ""
				if text != "" && !figure && !table {
					number = numberedBookmarkText(block.Paragraph, numbering)
				}
				if number != "" {
					numberTexts[key] = number
				}
				textReference := !figure && !table && text != ""
				bookmarks = append(bookmarks, BookmarkInfo{Name: name, ParagraphID: block.Paragraph.ID, Figure: figure, Table: table,
					RenameEditable: targets[block.Paragraph.ID].kind == "bookmark_paragraph", TextReference: textReference,
					PageReference: !figure && !table && (textReference || isBodyPointBookmark(&index, marker)), NumberReference: number != ""})
			}
		}
	}
	var external map[string]string
	readExternal := func() {
		external = make(map[string]string)
		rels, err := parseXML(p.partData(documentRelationships, nil))
		if err != nil {
			return
		}
		for _, rel := range rels.children {
			if rel.name.Space == packageRelNS && rel.name.Local == "Relationship" && attribute(rel, "", "Type") == officeRelNS+"/hyperlink" && attribute(rel, "", "TargetMode") == "External" {
				raw := attribute(rel, "", "Target")
				if safeLink(raw) {
					external[attribute(rel, "", "Id")] = raw
				}
			}
		}
	}
	project := func(paragraph *Paragraph) {
		for i := range paragraph.Runs {
			run := &paragraph.Runs[i]
			t, ok := targets[run.ID]
			if !ok {
				continue
			}
			if t.kind == "bookmark_ref" {
				kind := t.bookmarkReferenceKind
				key := strings.ToLower(t.text)
				if kind == "PAGEREF" && names[key] != "" {
					run.Link = &LinkInfo{Bookmark: names[key], Field: true, PlainReference: t.plainBookmarkReference, PageReference: true}
				} else if kind == "number" && names[key] != "" {
					if number := numberTexts[key]; number != "" {
						run.Text = number
					}
					run.Link = &LinkInfo{Bookmark: names[key], Field: true, PlainReference: t.plainBookmarkReference}
				} else if kind == "REF" && referenceTexts[key] != "" {
					text := referenceTexts[key]
					run.Link = &LinkInfo{Bookmark: names[key], Field: true, PlainReference: t.plainBookmarkReference, RefreshNeeded: t.refreshableBookmarkRef && run.Text != text}
					run.Text = text
				} else if index.names[key] == 0 {
					// Keep the stored result visible. A resolved field can be
					// refreshed or navigated, but an orphan must do neither.
					run.Link = &LinkInfo{
						Bookmark: t.text, Field: true, MissingTarget: true,
						PlainReference: t.plainBookmarkReference, PageReference: kind == "PAGEREF",
					}
				}
				continue
			}
			if t.kind != "hyperlink" || strings.TrimSpace(run.Text) == "" {
				continue
			}
			id, anchor := attribute(t.node, officeRelNS, "id"), attribute(t.node, wordNS, "anchor")
			if id != "" && anchor == "" {
				if external == nil {
					readExternal()
				}
				if raw := external[id]; raw != "" {
					run.Link = &LinkInfo{URL: raw}
				}
			} else if id == "" && names[strings.ToLower(anchor)] != "" {
				run.Link = &LinkInfo{Bookmark: names[strings.ToLower(anchor)], BookmarkEditable: t.linkAnchorEditable}
			}
		}
	}
	for i := range blocks {
		block := &blocks[i]
		if block.Paragraph != nil {
			project(block.Paragraph)
		}
		for j := range block.Rows {
			for k := range block.Rows[j].Cells {
				for l := range block.Rows[j].Cells[k].Paragraphs {
					project(&block.Rows[j].Cells[k].Paragraphs[l])
				}
			}
		}
	}
	return bookmarks
}
