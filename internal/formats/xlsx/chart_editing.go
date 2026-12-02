package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

type ChartSource struct {
	NameCell      string `json:"nameCell,omitempty" jsonschema:"Optional same-sheet cell for the series label"`
	CategoryRange string `json:"categoryRange" jsonschema:"Same-sheet row or column of category labels"`
	ValueRange    string `json:"valueRange" jsonschema:"Same-sheet row or column of matching numeric values"`
}

type ChartInput struct {
	Kind   string        `json:"kind,omitempty" jsonschema:"Chart kind for add_chart. col, line or pie"`
	Series []ChartSource `json:"series" jsonschema:"One to eight series for add_chart, or one series for set_chart_series"`
}

func isChartAuthoringOperation(kind string) bool {
	return kind == "add_chart" || kind == "set_chart_series"
}

func (s *Session) validateChartEditing(op Operation) error {
	if op.Chart == nil || len(op.Chart.Series) == 0 || len(op.Chart.Series) > maxChartSeries {
		return fmt.Errorf("a chart requires one to eight source series")
	}
	if _, _, err := excelize.CellNameToCoordinates(op.Cell); err != nil {
		return fmt.Errorf("invalid chart anchor cell")
	}
	if op.Type == "add_chart" {
		if op.Chart.Kind != "col" && op.Chart.Kind != "line" && op.Chart.Kind != "pie" {
			return fmt.Errorf("supported chart types are col, line and pie")
		}
		if op.Chart.Kind == "pie" && len(op.Chart.Series) != 1 {
			return fmt.Errorf("pie charts require one series")
		}
		if op.ObjectID != "" || op.ChartSeriesIndex != nil {
			return fmt.Errorf("chart creation does not accept an existing series position")
		}
		if op.Title != nil && (!utf8.ValidString(*op.Title) || len(*op.Title) > maxChartTitleBytes) {
			return fmt.Errorf("chart title exceeds the supported text limit")
		}
	} else {
		if op.ChartSeriesIndex == nil || *op.ChartSeriesIndex < 1 || *op.ChartSeriesIndex > maxChartSeries ||
			len(op.Chart.Series) != 1 || op.ObjectID == "" || op.Chart.Kind != "" || op.Title != nil || op.Chart.Series[0].NameCell != "" {
			return fmt.Errorf("chart series edit requires one series position and a chart identifier")
		}
		if _, err := chartObjectIndex(op.ObjectID); err != nil || !strings.HasPrefix(op.ObjectID, "chart-") {
			return fmt.Errorf("invalid chart identifier")
		}
	}
	return nil
}

func (s *Session) chartRange(sheet, raw string, numeric bool) (string, []string, error) {
	raw = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(raw), "$", ""))
	column, row, width, height, err := parseRange(raw)
	if err != nil || width > 1 && height > 1 || width*height > maxChartPoints {
		return "", nil, fmt.Errorf("chart data must use a same-sheet row or column of up to %d cells", maxChartPoints)
	}
	sheetFormula := "'" + strings.ReplaceAll(sheet, "'", "''") + "'!"
	start, err := excelize.CoordinatesToCellName(column, row, true)
	if err != nil {
		return "", nil, err
	}
	formula := sheetFormula + start
	if width*height > 1 {
		end, err := excelize.CoordinatesToCellName(column+width-1, row+height-1, true)
		if err != nil {
			return "", nil, err
		}
		formula += ":" + end
	}
	values := s.chartReferenceValues(formula)
	if len(values) != width*height {
		return "", nil, fmt.Errorf("some chart cells cannot be read")
	}
	for index, value := range values {
		if numeric {
			cell, err := excelize.CoordinatesToCellName(column+index%width, row+index/width)
			if err != nil {
				return "", nil, err
			}
			kind, err := s.file.GetCellType(sheet, cell)
			if err != nil || (kind != excelize.CellTypeNumber && kind != excelize.CellTypeFormula && kind != excelize.CellTypeUnset) {
				return "", nil, fmt.Errorf("chart values must be finite saved numbers")
			}
			number, err := strconv.ParseFloat(value, 64)
			if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
				return "", nil, fmt.Errorf("chart values must be finite saved numbers")
			}
		} else if !utf8.ValidString(value) || len(value) > maxChartLabelBytes {
			return "", nil, fmt.Errorf("chart labels may contain up to %d bytes", maxChartLabelBytes)
		}
	}
	return formula, values, nil
}

type chartSeriesSource struct {
	name, category, value string
	names, labels, values []string
}

func (s *Session) nativeChartSources(op Operation) ([]chartSeriesSource, error) {
	result := make([]chartSeriesSource, 0, len(op.Chart.Series))
	for _, spec := range op.Chart.Series {
		var series chartSeriesSource
		var err error
		series.category, series.labels, err = s.chartRange(op.Sheet, spec.CategoryRange, false)
		if err != nil {
			return nil, err
		}
		series.value, series.values, err = s.chartRange(op.Sheet, spec.ValueRange, true)
		if err != nil {
			return nil, err
		}
		if len(series.labels) != len(series.values) {
			return nil, fmt.Errorf("chart category and value ranges must have the same number of cells")
		}
		if spec.NameCell != "" {
			if _, _, err := excelize.CellNameToCoordinates(spec.NameCell); err != nil {
				return nil, fmt.Errorf("the series label must be one cell")
			}
			series.name, series.names, err = s.chartRange(op.Sheet, spec.NameCell, false)
			if err != nil {
				return nil, err
			}
		}
		result = append(result, series)
	}
	return result, nil
}

func (s *Session) addChartToWorkbook(content []byte, op Operation, series []chartSeriesSource) ([]byte, error) {
	chart := excelize.Chart{Type: excelize.Col}
	switch op.Chart.Kind {
	case "line":
		chart.Type = excelize.Line
	case "pie":
		chart.Type = excelize.Pie
	}
	if op.Title != nil && *op.Title != "" {
		chart.Title.Paragraph = []excelize.RichTextRun{{Text: *op.Title}}
	}
	for _, item := range series {
		chart.Series = append(chart.Series, excelize.ChartSeries{Name: item.name, Categories: item.category, Values: item.value})
	}
	// Use Excelize only for a new chart's standalone definition. It never
	// serializes the user's workbook or rewrites any existing drawing anchors.
	builder := excelize.NewFile()
	defer builder.Close()
	if err := builder.AddChart("Sheet1", "A1", &chart); err != nil {
		return nil, err
	}
	raw, err := packageBytes(builder, "xl/charts/chart1.xml")
	if err != nil {
		return nil, err
	}
	for i, item := range series {
		raw, err = rewriteChartSeries(raw, i, item)
		if err != nil {
			return nil, err
		}
	}
	col, row, _ := excelize.CellNameToCoordinates(op.Cell)
	from := drawingMarker{Column: col - 1, Row: row - 1}
	to, err := s.objectEndMarkerLocked(op.Sheet, from, 384, 224)
	if err != nil {
		return nil, err
	}
	return addWorkbookDrawing(content, op.Sheet, "chart", "xl/charts", "xml",
		"application/vnd.openxmlformats-officedocument.drawingml.chart+xml", raw, func(id uint32, rid string) []byte {
			return chartAnchor(from, to, id, rid)
		})
}

func chartAnchor(from, to drawingMarker, id uint32, rid string) []byte {
	marker := func(tag string, item drawingMarker) string {
		return fmt.Sprintf(`<xdr:%s><xdr:col>%d</xdr:col><xdr:colOff>%d</xdr:colOff><xdr:row>%d</xdr:row><xdr:rowOff>%d</xdr:rowOff></xdr:%s>`,
			tag, item.Column, item.ColumnOffset, item.Row, item.RowOffset, tag)
	}
	return fmt.Appendf(nil, `<xdr:twoCellAnchor xmlns:xdr="%s" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="%s">%s%s<xdr:graphicFrame><xdr:nvGraphicFramePr><xdr:cNvPr id="%d" name="Chart %d"/><xdr:cNvGraphicFramePr/></xdr:nvGraphicFramePr><xdr:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/></xdr:xfrm><a:graphic><a:graphicData uri="%s"><c:chart xmlns:c="%s" r:id="%s"/></a:graphicData></a:graphic></xdr:graphicFrame><xdr:clientData/></xdr:twoCellAnchor>`,
		drawingNamespace, officeRelNS, marker("from", from), marker("to", to), id, id, chartNamespace, chartNamespace, rid)
}

func (s *Session) editChartInWorkbook(content []byte, op Operation, series chartSeriesSource) ([]byte, error) {
	parts, sheetPart, _, err := conditionalPackageParts(content, op.Sheet)
	if err != nil {
		return nil, err
	}
	sheet, err := readPackageXML[worksheetPackage](parts, sheetPart)
	if err != nil {
		return nil, err
	}
	drawing, err := localPartReference(parts, sheetPart, sheet.Drawing.RID, "drawing")
	if err != nil {
		return nil, err
	}
	if path.Dir(drawing) != "xl/drawings" {
		return nil, fmt.Errorf("unsupported worksheet drawing path")
	}
	if err := independentDrawingReference(parts, drawing, "xl/worksheets", "drawing"); err != nil {
		return nil, err
	}
	anchors, err := readPackageXML[drawingPackage](parts, drawing)
	if err != nil {
		return nil, err
	}
	i, _ := chartObjectIndex(op.ObjectID)
	if i < 0 || i >= len(anchors.Anchors) {
		return nil, fmt.Errorf("unknown chart")
	}
	anchor := anchors.Anchors[i]
	col, row, _ := excelize.CellNameToCoordinates(op.Cell)
	if anchor.From.Column != col-1 || anchor.From.Row != row-1 {
		return nil, fmt.Errorf("chart anchor no longer matches")
	}
	chart, err := localPartReference(parts, drawing, anchor.GraphicFrame.Chart.RID, "chart")
	if err != nil {
		return nil, err
	}
	if path.Dir(chart) != "xl/charts" || !chartStylesOnly(parts, chart) {
		return nil, fmt.Errorf("charts with external or related data cannot be edited")
	}
	if err := independentDrawingReference(parts, chart, "xl/drawings", "chart"); err != nil {
		return nil, err
	}
	raw, err := readWorksheetForValidation(parts[chart])
	if err != nil {
		return nil, err
	}
	selected := *op.ChartSeriesIndex - 1
	edits, err := chartSeriesSpans(raw, selected)
	if err != nil {
		return nil, err
	}
	for _, field := range edits {
		if field.field != "tx" && chartLocalReference(s, op.Sheet, field.formula) == "" {
			return nil, fmt.Errorf("only existing same-sheet chart sources can be edited")
		}
	}
	raw, err = rewriteChartSeries(raw, selected, series)
	if err != nil {
		return nil, err
	}
	return replaceZIPParts(content, map[string][]byte{chart: raw})
}

func chartStylesOnly(parts map[string]*zip.File, chart string) bool {
	relsPath := partRelationshipsPath(chart)
	if parts[relsPath] == nil {
		return true
	}
	rels, err := readPackageXML[packageRelationships](parts, relsPath)
	if err != nil {
		return false
	}
	const styleRelationship = "http://schemas.microsoft.com/office/2011/relationships/chart"
	seen := make(map[string]bool, len(rels.Items))
	for _, rel := range rels.Items {
		if rel.ID == "" || seen[rel.ID] || (rel.Type != styleRelationship+"Style" && rel.Type != styleRelationship+"ColorStyle") ||
			(rel.Mode != "" && rel.Mode != "Internal") || strings.ContainsAny(rel.Target, ":?#\\") {
			return false
		}
		target := resolvePackageTarget(chart, rel.Target)
		if target == chart || path.Dir(target) != path.Dir(chart) || parts[target] == nil {
			return false
		}
		seen[rel.ID] = true
	}
	return true
}

type chartSpan struct {
	start, end int
	field      string
	formula    string
}

func chartSeriesSpans(raw []byte, wanted int) ([]chartSpan, error) {
	d := xml.NewDecoder(bytes.NewReader(raw))
	var stack []xml.Name
	charts, series := 0, -1
	var seenCategory, seenValue bool
	var current *chartSpan
	var formulaSeen bool
	var result []chartSpan
	for {
		start := int(d.InputOffset())
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch item := token.(type) {
		case xml.StartElement:
			stack = append(stack, item.Name)
			switch {
			case len(stack) == 4 && matchesChartPath(stack[:3], "chartSpace", "chart", "plotArea") &&
				item.Name.Space == chartNamespace && strings.HasSuffix(item.Name.Local, "Chart"):
				charts++
				if charts != 1 || !slices.Contains([]string{"barChart", "lineChart", "pieChart", "doughnutChart", "areaChart"}, item.Name.Local) {
					return nil, fmt.Errorf("combination or unsupported chart type cannot be edited")
				}
			case len(stack) == 5 && item.Name == (xml.Name{Space: chartNamespace, Local: "ser"}) && matchesChartPath(stack[:3], "chartSpace", "chart", "plotArea"):
				series++
			case len(stack) == 6 && series == wanted && item.Name.Space == chartNamespace && matchesChartPath(stack[:3], "chartSpace", "chart", "plotArea") && stack[4] == (xml.Name{Space: chartNamespace, Local: "ser"}):
				if item.Name.Local == "cat" || item.Name.Local == "val" || item.Name.Local == "tx" {
					for _, prior := range result {
						if prior.field == item.Name.Local {
							return nil, fmt.Errorf("ambiguous chart series")
						}
					}
					current = &chartSpan{field: item.Name.Local, start: start}
					formulaSeen = false
				}
			case len(stack) == 7 && current != nil && current.field != "tx":
				if item.Name.Space != chartNamespace || (item.Name.Local != "strRef" && item.Name.Local != "numRef") ||
					(current.field == "val" && item.Name.Local != "numRef") {
					return nil, fmt.Errorf("chart series uses an unsupported data source")
				}
			case len(stack) == 8 && current != nil && item.Name == (xml.Name{Space: chartNamespace, Local: "f"}):
				if formulaSeen {
					return nil, fmt.Errorf("ambiguous chart series formula")
				}
				formulaSeen = true
			}
		case xml.CharData:
			if len(stack) == 8 && current != nil && stack[7] == (xml.Name{Space: chartNamespace, Local: "f"}) {
				current.formula += string(item)
			}
		case xml.EndElement:
			if len(stack) == 6 && current != nil {
				current.end = int(d.InputOffset())
				seenCategory = seenCategory || current.field == "cat" && formulaSeen && current.formula != ""
				seenValue = seenValue || current.field == "val" && formulaSeen && current.formula != ""
				result = append(result, *current)
				current = nil
			}
			stack = stack[:len(stack)-1]
		}
	}
	if charts != 1 || !seenCategory || !seenValue {
		return nil, fmt.Errorf("selected chart series does not have editable category and value references")
	}
	return result, nil
}

func matchesChartPath(actual []xml.Name, names ...string) bool {
	for i, name := range names {
		if actual[i] != (xml.Name{Space: chartNamespace, Local: name}) {
			return false
		}
	}
	return true
}

func chartLocalReference(s *Session, sheet, formula string) string {
	separator := strings.LastIndex(formula, "!")
	if separator < 1 {
		return ""
	}
	owner := strings.ReplaceAll(strings.Trim(formula[:separator], "'"), "''", "'")
	if owner != sheet || !s.hasSheet(owner) {
		return ""
	}
	ref := strings.ReplaceAll(formula[separator+1:], "$", "")
	_, _, width, height, err := parseRange(ref)
	if err != nil || width > 1 && height > 1 || width*height > maxChartPoints {
		return ""
	}
	return ref
}

func rewriteChartSeries(raw []byte, index int, input chartSeriesSource) ([]byte, error) {
	spans, err := chartSeriesSpans(raw, index)
	if err != nil {
		return nil, err
	}
	for i := len(spans) - 1; i >= 0; i-- {
		span := spans[i]
		var formula string
		var points []string
		var number bool
		switch span.field {
		case "tx":
			if input.name == "" {
				continue
			}
			formula, points = input.name, input.names
		case "cat":
			formula, points = input.category, input.labels
		case "val":
			formula, points, number = input.value, input.values, true
		}
		replacement, err := chartSourceXML(span.field, formula, points, number)
		if err != nil {
			return nil, err
		}
		raw = replaceValidationBytes(raw, span.start, span.end, replacement)
	}
	return raw, nil
}

func chartSourceXML(tag, formula string, points []string, number bool) ([]byte, error) {
	var raw bytes.Buffer
	prefix := "str"
	if number {
		prefix = "num"
	}
	fmt.Fprintf(&raw, `<c:%s xmlns:c="%s"><c:%sRef><c:f>`, tag, chartNamespace, prefix)
	if err := xml.EscapeText(&raw, []byte(formula)); err != nil {
		return nil, err
	}
	fmt.Fprintf(&raw, "</c:f><c:%sCache>", prefix)
	if number {
		raw.WriteString("<c:formatCode>General</c:formatCode>")
	}
	fmt.Fprintf(&raw, `<c:ptCount val="%d"/>`, len(points))
	for i, point := range points {
		fmt.Fprintf(&raw, `<c:pt idx="%d"><c:v>`, i)
		if err := xml.EscapeText(&raw, []byte(point)); err != nil {
			return nil, err
		}
		raw.WriteString("</c:v></c:pt>")
	}
	fmt.Fprintf(&raw, "</c:%sCache></c:%sRef></c:%s>", prefix, prefix, tag)
	return raw.Bytes(), nil
}
