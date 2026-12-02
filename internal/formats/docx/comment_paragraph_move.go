package docx

import (
	"strconv"
	"strings"
)

func plainBodyCommentReference(run *node) *node {
	reference := singleFieldRun(run, "commentReference")
	if reference != nil && plainCommentMarker(reference) {
		return reference
	}
	return nil
}

func plainCommentMarker(marker *node) bool {
	if len(marker.children) != 0 || strings.TrimSpace(marker.text.String()) != "" {
		return false
	}
	id, err := strconv.ParseInt(marker.attr("id"), 10, 32)
	if err != nil || id < 0 || strconv.FormatInt(id, 10) != marker.attr("id") {
		return false
	}
	ids := 0
	for _, attr := range marker.attrs {
		if isNamespaceAttribute(attr) {
			continue
		}
		if attr.Name.Space != wordNS || attr.Name.Local != "id" {
			return false
		}
		ids++
	}
	return ids == 1
}

type commentMarkerSet struct {
	start, end, reference *node
	duplicate             bool
}

func documentCommentMarkers(body *node) map[int64]*commentMarkerSet {
	owners := map[int64]*commentMarkerSet{}
	var scan func(*node)
	scan = func(n *node) {
		if n.is("commentRangeStart") || n.is("commentRangeEnd") || n.is("commentReference") {
			if id, err := strconv.ParseInt(n.attr("id"), 10, 32); err == nil && id >= 0 {
				markers := owners[id]
				if markers == nil {
					markers = &commentMarkerSet{}
					owners[id] = markers
				}
				slot := &markers.reference
				if n.is("commentRangeStart") {
					slot = &markers.start
				} else if n.is("commentRangeEnd") {
					slot = &markers.end
				}
				markers.duplicate = markers.duplicate || *slot != nil
				*slot = n
			}
		}
		for _, child := range n.children {
			scan(child)
		}
	}
	scan(body)
	return owners
}

func containedCommentMarkers(paragraph *node, owners map[int64]*commentMarkerSet) []*node {
	var ranges []*node
	for _, child := range paragraph.children {
		if child.is("commentRangeStart") || child.is("commentRangeEnd") {
			id, err := strconv.ParseInt(child.attr("id"), 10, 32)
			markers := owners[id]
			if err != nil || !plainCommentMarker(child) || markers == nil || markers.duplicate ||
				markers.start == nil || markers.end == nil || markers.reference == nil ||
				markers.start.parent != paragraph || markers.end.parent != paragraph ||
				markers.reference.parent.parent != paragraph ||
				markers.start.start >= markers.end.start || markers.end.start >= markers.reference.start ||
				plainBodyCommentReference(markers.reference.parent) != markers.reference {
				return nil
			}
			ranges = append(ranges, child)
		} else if reference := plainBodyCommentReference(child); reference != nil {
			id, _ := strconv.ParseInt(reference.attr("id"), 10, 32)
			markers := owners[id]
			if markers == nil || markers.start == nil || markers.start.parent != paragraph {
				return nil
			}
		}
	}
	return ranges
}

func markCommentParagraphs(root *node, paragraphs map[*node]*Paragraph, protected map[*node]bool, targets map[string]target) {
	body := root.child("body")
	if !body.has("commentRangeStart") || body.has("permStart") || body.has("permEnd") {
		return
	}
	owners := documentCommentMarkers(body)
	candidates := map[*node]bool{}
	ignored := map[*node]bool{}
	for p, view := range paragraphs {
		if view.List != nil || !p.has("commentRangeStart") || !structuralParagraphContents(p, root.source, "comment", nil) {
			continue
		}
		if markers := containedCommentMarkers(p, owners); len(markers) != 0 {
			candidates[p] = true
			for _, marker := range markers {
				ignored[marker] = true
			}
		}
	}
	if len(candidates) == 0 {
		return
	}
	markBodyParagraphMoves(root, paragraphs, protected, ignored, func(p *node) bool {
		return candidates[p]
	}, func(p, before, after *node) {
		if before != nil && paragraphs[before].List != nil {
			before = nil
		}
		if after != nil && paragraphs[after].List != nil {
			after = nil
		}
		if before == nil && after == nil {
			return
		}
		paragraph := paragraphs[p]
		paragraph.MoveCommentUp, paragraph.MoveCommentDown = before != nil, after != nil
		targets[paragraph.ID] = target{kind: "comment_paragraph", paragraph: p, moveUp: before, moveDown: after}
	})
}

func (p *documentPackage) validateCommentParagraphMoves(blocks []Block, targets map[string]target) {
	var counts map[int64]int
	canonical := map[int64]bool{}
	for _, block := range blocks {
		paragraph := block.Paragraph
		if paragraph == nil || !paragraph.MoveCommentUp && !paragraph.MoveCommentDown {
			continue
		}
		if counts == nil {
			counts = map[int64]int{}
			if _, _, comments, err := p.commentsPart(nil); err == nil && comments != nil {
				for _, comment := range comments.children {
					if id, err := strconv.ParseInt(comment.attr("id"), 10, 32); comment.is("comment") && err == nil {
						counts[id]++
						canonical[id] = comment.attr("id") == strconv.FormatInt(id, 10)
					}
				}
			}
		}
		move := targets[paragraph.ID]
		for _, marker := range move.paragraph.children {
			if !marker.is("commentRangeStart") {
				continue
			}
			id, _ := strconv.ParseInt(marker.attr("id"), 10, 32)
			if counts[id] != 1 || !canonical[id] {
				paragraph.MoveCommentUp, paragraph.MoveCommentDown = false, false
				delete(targets, paragraph.ID)
				break
			}
		}
	}
}
