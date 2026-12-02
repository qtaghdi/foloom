package docx

func projectedCommentParagraphs(body *node, blocks []Block) map[*node]string {
	locations := map[*node]string{}
	blockIndex := 0
	for _, child := range body.children {
		if !isProjectedBodyBlock(child) {
			continue
		}
		block := blocks[blockIndex]
		blockIndex++
		if child.is("p") && block.Paragraph != nil {
			locations[child] = block.Paragraph.ID
		}
		if child.is("tbl") && block.Type == "table" {
			indexCellCommentParagraphs(child, block.Rows, locations)
		}
	}
	return locations
}

// Match the direct Word table rows, cells and paragraphs the editor projects.
// Nested stories are not navigable by a body paragraph ID.
func indexCellCommentParagraphs(table *node, rows []Row, locations map[*node]string) {
	rowIndex := 0
	for _, row := range table.children {
		if !row.is("tr") {
			continue
		}
		cells := rows[rowIndex].Cells
		rowIndex++
		cellIndex := 0
		for _, cell := range row.children {
			if !cell.is("tc") {
				continue
			}
			paragraphs := cells[cellIndex].Paragraphs
			cellIndex++
			paragraphIndex := 0
			for _, paragraph := range cell.children {
				if paragraph.is("p") {
					locations[paragraph] = paragraphs[paragraphIndex].ID
					paragraphIndex++
				}
			}
		}
	}
}

func projectedCommentLocation(markers *commentMarkerSet, paragraphs map[*node]string) (string, string) {
	if markers == nil {
		return "", "missing_reference"
	}
	if markers.duplicate {
		return "", "ambiguous_markers"
	}
	ref := markers.reference
	if ref == nil {
		return "", "missing_reference"
	}
	if !ref.parent.is("r") || paragraphs[ref.parent.parent] == "" {
		return "", "unsupported_story"
	}
	if !plainCommentMarker(ref) {
		return "", "invalid_range"
	}
	if markers.start == nil && markers.end == nil {
		return paragraphs[ref.parent.parent], ""
	}
	if markers.start == nil || markers.end == nil || !plainCommentMarker(markers.start) ||
		!plainCommentMarker(markers.end) || markers.start.start >= markers.end.start || markers.end.start >= ref.start {
		return "", "invalid_range"
	}
	if paragraphs[markers.start.parent] == "" || paragraphs[markers.end.parent] == "" {
		return "", "unsupported_story"
	}
	return paragraphs[markers.start.parent], ""
}
