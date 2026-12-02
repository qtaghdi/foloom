package docx

import (
	"strconv"
	"strings"
)

// An inline chart can use the fixed grid only when every row agrees with it.
// The bounds exclude explicit cell margins and have no inherited table style.
func chartTableColumnWidths(table *node, grid tableGrid) []int {
	props := table.child("tblPr")
	if props.child("tblLayout").attr("type") != "fixed" || countChild(props, "tblLayout") != 1 ||
		countChild(props, "tblW") != 1 || countChild(props, "tblCellMar") != 1 {
		return nil
	}
	for _, child := range props.children {
		if child.name.Space != wordNS ||
			!strings.Contains(" tblW tblLayout tblCellMar tblInd jc ", " "+child.name.Local+" ") {
			return nil
		}
	}
	margins := props.child("tblCellMar")
	leftRight, seen := 0, map[string]bool{}
	for _, margin := range margins.children {
		name := margin.name.Local
		if name == "left" {
			name = "start"
		}
		if name == "right" {
			name = "end"
		}
		if margin.name.Space != wordNS || !strings.Contains(" top bottom start end ", " "+name+" ") || seen[name] {
			return nil
		}
		seen[name] = true
		width, good := chartCellTwips(margin)
		if !good {
			return nil
		}
		if name == "start" || name == "end" {
			leftRight += width
		}
	}
	if !seen["start"] || !seen["end"] {
		return nil
	}
	columnWidths := make([]int, len(grid.grid.children))
	total := 0
	for i, column := range grid.grid.children {
		width, err := strconv.Atoi(column.attr("w"))
		if err != nil || width <= leftRight || width > 31680 {
			return nil
		}
		total += width
		columnWidths[i] = width
	}
	if declared, ok := chartCellTwips(props.child("tblW")); !ok || declared != total {
		return nil
	}
	for i, row := range grid.cells {
		if grid.rows[i].child("tblPrEx") != nil {
			return nil
		}
		for j, cell := range row {
			cellProps := cell.child("tcPr")
			width, ok := chartCellTwips(cellProps.child("tcW"))
			if !ok || width != columnWidths[j] || countChild(cellProps, "tcW") != 1 {
				return nil
			}
			for _, child := range cellProps.children {
				if child.is("tcW") || child.is("tcBorders") && len(child.children) == 0 &&
					len(child.attrs) == 0 && strings.TrimSpace(child.text.String()) == "" {
					continue
				}
				return nil
			}
		}
	}
	for i, width := range columnWidths {
		columnWidths[i] = min((width-leftRight)*635, maxImageExtent)
	}
	return columnWidths
}

func chartCellTwips(n *node) (int, bool) {
	if n == nil || len(n.children) != 0 || strings.TrimSpace(n.text.String()) != "" ||
		n.attr("type") != "dxa" || !movableVisualWordFields(n, "type", "w") {
		return 0, false
	}
	width, err := strconv.Atoi(n.attr("w"))
	return width, err == nil && width >= 0 && width <= 31680
}

func chartInSupportedCell(t target, data []byte, styles previewStyles, view *Paragraph) bool {
	if t.chartWidthLimit < 9525 || !singleDrawingParagraph(t, data) || !deletableInlineChart(t, data) ||
		view.List != nil || view.OutlineLevel != nil || view.PageBreakBefore || view.PageBreakAfter || view.ColumnBreakAfter ||
		!movableVisualParagraph(t.paragraph, data, styles, false, view) {
		return false
	}
	inline := singlePayload(t.run.child("drawing"))
	for _, attr := range inline.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != "" || attr.Value != "0" ||
			!strings.Contains(" distT distB distL distR ", " "+attr.Name.Local+" ")) {
			return false
		}
	}
	return true
}
