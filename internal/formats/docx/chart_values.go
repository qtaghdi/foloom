package docx

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const (
	maxChartPoints = 32
	maxChartSeries = 8
)

const chartInternalSeriesReferences = "internalSeriesReferences"

var chartDecimal = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]{1,3})?$`)

type ChartValueEdit struct {
	Series        *int   `json:"series,omitempty" jsonschema:"Zero-based series index from chartSeries, omit for legacy chartValues"`
	Point         *int   `json:"point" jsonschema:"Zero-based point index from the selected series"`
	ExpectedValue string `json:"expectedValue" jsonschema:"Exact current numeric string from the selected series"`
	Value         string `json:"value" jsonschema:"New number as a decimal string, absolute value at most 10^15"`
}

type ChartSeriesPreview struct {
	Name   string   `json:"name,omitempty"`
	Values []string `json:"values"`
}

type chartSeries struct {
	name   string
	points []*node
	ref    *node
	cells  []chartCell
}

type chartData struct {
	series         []chartSeries
	workbook       *chartWorkbook
	readOnlyReason string
}

func validChartValue(value string) bool {
	if len(value) > 64 || !chartDecimal.MatchString(value) {
		return false
	}
	number, err := strconv.ParseFloat(value, 64)
	return err == nil && math.Abs(number) <= 1e15
}

func chartLeafText(n *node, data []byte) string {
	if n == nil || len(n.children) != 0 || strings.ContainsRune(string(data[n.inner:n.endStart]), '<') {
		return ""
	}
	return n.text.String()
}

// A dense bounded numeric cache gives each displayed point and worksheet cell
// the same index. Gaps, duplicate indices and markup stay read-only.
func chartNumericPoints(cache *node, data []byte) []*node {
	if cache == nil {
		return nil
	}
	count := listInt(attribute(onlyChartChild(cache, "ptCount"), "", "val"), 0)
	if count < 1 || count > maxChartPoints {
		return nil
	}
	points := make([]*node, 0, count)
	for _, point := range cache.children {
		if point.name.Space != chartNS || point.name.Local != "pt" {
			continue
		}
		value := singlePayload(point)
		if len(points) == count || listInt(attribute(point, "", "idx"), -1) != len(points) ||
			value == nil || value.name.Space != chartNS || value.name.Local != "v" || !validChartValue(chartLeafText(value, data)) {
			return nil
		}
		points = append(points, value)
	}
	if len(points) != count {
		return nil
	}
	return points
}

func chartSeriesName(series *node, data []byte) string {
	title := onlyChartChild(series, "tx")
	name := chartLeafText(onlyChartChild(title, "v"), data)
	if name == "" {
		cached := onlyChartChild(onlyChartChild(title, "strRef"), "strCache")
		point := onlyChartChild(cached, "pt")
		if attribute(point, "", "idx") == "0" {
			name = chartLeafText(onlyChartChild(point, "v"), data)
		}
	}
	if !plainChartTitle(name) {
		return ""
	}
	return name
}

func parseChartSeries(family *node, data []byte) []chartSeries {
	var nodes []*node
	for _, child := range family.children {
		if child.name.Space == chartNS && child.name.Local == "ser" {
			nodes = append(nodes, child)
		}
	}
	if len(nodes) == 0 || len(nodes) > maxChartSeries || len(nodes) > 1 && family.name.Local == "pieChart" {
		return nil
	}
	series := make([]chartSeries, 0, len(nodes))
	identities := map[uint64]bool{}
	for _, seriesNode := range nodes {
		if len(nodes) > 1 {
			id, err := strconv.ParseUint(attribute(onlyChartChild(seriesNode, "idx"), "", "val"), 10, 32)
			if err != nil || identities[id] {
				return nil
			}
			identities[id] = true
		}
		payload := singlePayload(onlyChartChild(seriesNode, "val"))
		if payload == nil || payload.name.Space != chartNS {
			return nil
		}
		entry := chartSeries{name: chartSeriesName(seriesNode, data)}
		switch payload.name.Local {
		case "numLit":
			entry.points = chartNumericPoints(payload, data)
		case "numRef":
			entry.ref = onlyChartChild(payload, "f")
			if entry.ref == nil {
				return nil
			}
			entry.points = chartNumericPoints(onlyChartChild(payload, "numCache"), data)
		default:
			return nil
		}
		if len(entry.points) == 0 {
			return nil
		}
		series = append(series, entry)
	}
	return series
}

func (p *documentPackage) editableChartData(root *node, filename string, data []byte) chartData {
	plot := onlyChartChild(onlyChartChild(root, "chart"), "plotArea")
	family := chartFamily(plot)
	series := parseChartSeries(family, data)
	if len(series) == 0 {
		return chartData{}
	}
	external := onlyChartChild(root, "externalData")
	refs, valid := chartFormulaRefs(root)
	if !valid {
		return chartData{}
	}
	if external == nil {
		if len(refs) == 0 {
			return chartData{series: series}
		}
		return chartData{}
	}
	if family.name.Local == "pieChart" {
		return chartData{}
	}
	workbook := p.chartWorkbook(filename, attribute(external, officeRelNS, "id"))
	if workbook == nil || !workbook.bindSeries(series, refs, data) {
		return chartData{}
	}
	return chartData{series: series, workbook: workbook}
}

func internalChartData(root *node, data []byte) chartData {
	if onlyChartChild(root, "externalData") == nil {
		return chartData{}
	}
	family := chartFamily(onlyChartChild(onlyChartChild(root, "chart"), "plotArea"))
	if family == nil {
		return chartData{}
	}
	for _, series := range family.children {
		if series.name.Space != chartNS || series.name.Local != "ser" {
			continue
		}
		numRef := onlyChartChild(onlyChartChild(series, "val"), "numRef")
		ref := chartLeafText(onlyChartChild(numRef, "f"), data)
		if _, err := strconv.ParseUint(ref, 10, 32); err == nil {
			// Writer can retain the XLSX and replace some or all formulas
			// with internal indices that do not identify worksheet cells.
			return chartData{series: parseChartSeries(family, data), readOnlyReason: chartInternalSeriesReferences}
		}
	}
	return chartData{}
}

// Only simple category, series-title and value formulas can be mapped to a
// workbook without evaluation. Extensions may contain alternate data sources.
func chartFormulaRefs(root *node) ([]*node, bool) {
	if root.name.Space == chartNS {
		switch root.name.Local {
		case "multiLvlStrRef", "extLst":
			return nil, false
		case "numRef", "strRef":
			ref := onlyChartChild(root, "f")
			if ref == nil {
				return nil, false
			}
		case "f":
			payload := root.parent
			if payload == nil || payload.name.Space != chartNS || (payload.name.Local != "numRef" && payload.name.Local != "strRef") || payload.parent == nil {
				return nil, false
			}
			parent := payload.parent
			if parent.name.Space != chartNS || (parent.name.Local != "cat" && parent.name.Local != "tx" && parent.name.Local != "val") ||
				parent.parent == nil || parent.parent.name.Space != chartNS || parent.parent.name.Local != "ser" {
				return nil, false
			}
			return []*node{root}, true
		}
	}
	var refs []*node
	for _, child := range root.children {
		found, valid := chartFormulaRefs(child)
		if !valid {
			return nil, false
		}
		refs = append(refs, found...)
	}
	return refs, true
}

func (p *documentPackage) updateChartValue(t target, counts map[string]int, edit ChartValueEdit, changes map[string][]byte) error {
	relationship := chartRelationshipID(t.run)
	if !p.uniqueChart(relationship, counts) {
		return fmt.Errorf("unsupported or shared DOCX chart data")
	}
	root, filename, data := p.localChartPart(relationship)
	if internalChartData(root, data).readOnlyReason != "" {
		return fmt.Errorf("DOCX chart internal series references do not identify source cells")
	}
	if plainChartTitleNode(root, data) == nil {
		return fmt.Errorf("unsupported DOCX chart data")
	}
	available := p.editableChartData(root, filename, data)
	index := 0
	if edit.Series != nil {
		index = *edit.Series
	} else if len(available.series) != 1 || available.workbook != nil {
		return fmt.Errorf("DOCX chart data requires a series index")
	}
	if index < 0 || index >= len(available.series) || edit.Point == nil || !validChartValue(edit.Value) || edit.Value == edit.ExpectedValue {
		return fmt.Errorf("invalid DOCX chart series, point or numeric value")
	}
	series := available.series[index]
	if *edit.Point < 0 || *edit.Point >= len(series.points) {
		return fmt.Errorf("invalid DOCX chart point")
	}
	point := series.points[*edit.Point]
	if point.text.String() != edit.ExpectedValue {
		return fmt.Errorf("stale DOCX chart point value")
	}
	if workbook := available.workbook; workbook != nil {
		updated, err := workbook.replaceCell(series.cells[*edit.Point], edit.Value)
		if err != nil {
			return err
		}
		changes[workbook.filename] = updated
	}
	changes[filename] = replaceChartText(data, point, edit.Value)
	return nil
}

func replaceChartText(data []byte, n *node, value string) []byte {
	updated := make([]byte, 0, len(data)-n.endStart+n.inner+len(value))
	updated = append(updated, data[:n.inner]...)
	updated = append(updated, value...)
	return append(updated, data[n.endStart:]...)
}
