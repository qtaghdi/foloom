package docx

import (
	"bytes"
	"strconv"
	"strings"
)

type pictureCaptionMoves struct {
	nativeCaptions, nativeTables map[*node]bool
	bookmarks, ranged            map[*node]bool
}

// Protect whole ranges, except for bookmarks that wrap exactly the field
// moving with a caption. The native exceptions are only for this movement;
// they do not make the fields writable or permit general table edits.
func pictureCaptionMoveBounds(root *node) *pictureCaptionMoves {
	body := root.child("body")
	if !body.has("drawing") || !body.has("fldSimple") && !body.has("fldChar") || body.has("permStart") || body.has("permEnd") {
		return nil
	}
	moves := &pictureCaptionMoves{
		nativeCaptions: map[*node]bool{},
		nativeTables:   map[*node]bool{},
		bookmarks:      figureBookmarkMarkers(root),
	}
	if moves.bookmarks == nil {
		moves.bookmarks = map[*node]bool{}
	}
	if body.has("fldChar") {
		index := readBookmarks(root)
		var visit func(*node)
		visit = func(node *node) {
			if !node.is("p") {
				for _, child := range node.children {
					visit(child)
				}
				return
			}
			start, end, ok := writerFigureCaptionForMove(node, root.source)
			if !ok || start != nil && !index.safeStart(start) {
				return
			}
			if start != nil {
				moves.bookmarks[start], moves.bookmarks[end] = true, true
			}
			moves.nativeCaptions[node] = true
			if node.parent.is("tc") {
				moves.nativeTables[node.parent.parent.parent] = true
			}
		}
		visit(body)
	}
	ranged, valid := bodyRangeBlocksExcept(body, moves.bookmarks)
	if !valid {
		return nil
	}
	moves.ranged = ranged
	return moves
}

func writerFigureCaptionForMove(p *node, data []byte) (start, end *node, ok bool) {
	if pictureCaptionBody(p) == nil || bytes.Contains(data[p.start:p.end], []byte("<!--")) {
		return nil, nil, false
	}
	field := localComplexFieldResult(p, data)
	if field == nil || !supportedFigureSequence(field.instruction) {
		return nil, nil, false
	}
	if number, err := strconv.ParseInt(field.text.text.String(), 10, 32); err != nil || number < 1 {
		return nil, nil, false
	}
	runs := tocParagraphRuns(p)
	switch len(runs) - len(field.runs) {
	case 2:
		if runs[1] != field.runs[0] || runs[len(runs)-2] != field.runs[len(field.runs)-1] {
			return nil, nil, false
		}
	case 4:
		start, end = runs[1], runs[len(runs)-2]
		if !localFigureBookmarkPair(start, end) || runs[2] != field.runs[0] || runs[len(runs)-3] != field.runs[len(field.runs)-1] {
			return nil, nil, false
		}
	default:
		return nil, nil, false
	}
	prefix, label := singleFieldRun(runs[0], "t"), singleFieldRun(runs[len(runs)-1], "t")
	if prefix == nil || label == nil || !plainTextAttributes(prefix) || !plainTextAttributes(label) ||
		prefix.text.String() != "그림 " {
		return nil, nil, false
	}
	text, hasPrefix := strings.CutPrefix(label.text.String(), ". ")
	if !hasPrefix || strings.TrimSpace(text) == "" || len(text) > 1024 || !validText(text) {
		return nil, nil, false
	}
	return start, end, true
}

func (m *pictureCaptionMoves) allowsNativeTable(table *node) bool {
	if m == nil || !m.nativeTables[table] || m.ranged[table] || table.has("tblpPr") {
		return false
	}
	_, safe := simpleTableExceptCaptionBookmarks(table, m.bookmarks)
	return safe
}

func (m *pictureCaptionMoves) markCell(cell *node, paragraphs []Paragraph, protected map[*node]bool, targets map[string]target, data []byte, styles previewStyles, simple bool) {
	if m == nil || len(paragraphs) < 3 || !cell.has("drawing") {
		return
	}
	projections := make(map[*node]*Paragraph, len(paragraphs))
	index := 0
	for _, child := range cell.children {
		if child.is("p") {
			projections[child] = &paragraphs[index]
			index++
		}
	}
	m.markContainer(cell, projections, protected, targets, data, styles, simple)
}

// The entire caption swaps with its adjacent inline drawing across one
// ordinary sibling. No SEQ fields can pass each other.
func (m *pictureCaptionMoves) markContainer(container *node, paragraphs map[*node]*Paragraph, protected map[*node]bool, targets map[string]target, data []byte, styles previewStyles, simple bool) {
	if m == nil {
		return
	}
	safe := func(p *node, native, neighbor bool) bool {
		view := paragraphs[p]
		if view == nil || protected[p] || m.ranged[p] || view.PageBreakBefore || view.PageBreakAfter || view.ColumnBreakAfter ||
			p.has("lastRenderedPageBreak") {
			return false
		}
		if native {
			return view.List == nil && view.OutlineLevel == nil && (!neighbor || view.StructureEditable) &&
				movableVisualParagraph(p, data, styles, neighbor, view)
		}
		return plainVisualParagraphProperties(p) && (!neighbor || view.StructureEditable)
	}
	children := container.children
	for i := 0; i+1 < len(children); i++ {
		picture, caption := children[i], children[i+1]
		native := m.nativeCaptions[caption]
		if !picture.has("drawing") || !safe(picture, native, false) || !safe(caption, native, false) ||
			!whitespaceBetween(data, picture, caption) {
			continue
		}
		if !native {
			label, _ := editableCaptionParagraph(caption, data)
			if !simple || label == nil || strings.TrimSpace(caption.text.String()) != "" || caption.has("rPrChange") {
				continue
			}
		}
		for _, run := range paragraphs[picture].Runs {
			t := targets[run.ID]
			if t.kind != "picture" || protected[t.run] || (container.is("tc") && !native && !t.pictureCellCaption) ||
				!singleDrawingParagraph(t, data) || !sameDrawingName(t.run.child("drawing").children[0], "inline") {
				continue
			}
			t.moveCaption = caption
			if i > 0 {
				before := children[i-1]
				if safe(before, native, true) && whitespaceBetween(data, before, picture) {
					t.moveUp = before
				}
			}
			if i+2 < len(children) {
				after := children[i+2]
				if safe(after, native, true) && whitespaceBetween(data, caption, after) {
					t.moveDown = after
				}
			}
			targets[run.ID] = t
		}
	}
}
