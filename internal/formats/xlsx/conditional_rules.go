package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var ErrConditionalFormatting = errors.New("conditional formatting rejected")

type ConditionalRule struct {
	Priority    *int     `json:"priority,omitempty" jsonschema:"New priority if free; omitted to keep the current priority or append"`
	Operator    string   `json:"operator" jsonschema:"between, notBetween, equal, notEqual, greaterThan, greaterThanOrEqual, lessThan, or lessThanOrEqual"`
	Minimum     *float64 `json:"minimum,omitempty" jsonschema:"First numeric operand"`
	Maximum     *float64 `json:"maximum,omitempty" jsonschema:"Second numeric operand for between and notBetween"`
	MinimumCell string   `json:"minimumCell,omitempty" jsonschema:"Absolute cell on the rule worksheet instead of a numeric minimum"`
	MaximumCell string   `json:"maximumCell,omitempty" jsonschema:"Absolute cell on the rule worksheet instead of a numeric maximum"`
	Fill        string   `json:"fill" jsonschema:"Solid fill color as #RRGGBB"`
}

type EditableConditionalRule struct {
	Range            string `json:"range"`
	ExistingPriority int    `json:"existingPriority"`
	ConditionalRule
}

var conditionalFillPattern = regexp.MustCompile(`^#[[:xdigit:]]{6}$`)

func isConditionalOperation(kind string) bool {
	return kind == "set_conditional_format" || kind == "delete_conditional_format"
}

func validateConditionalOperation(op Operation) error {
	if _, err := validationRef(op.Range); err != nil {
		return err
	}
	if op.RulePriority != nil && *op.RulePriority < 1 {
		return fmt.Errorf("%w: existing priority must be positive", ErrConditionalFormatting)
	}
	if op.Type == "delete_conditional_format" {
		if op.Conditional != nil || op.RulePriority == nil {
			return fmt.Errorf("%w: deletion requires the existing priority only", ErrConditionalFormatting)
		}
		return nil
	}
	if op.Conditional == nil || !op.Conditional.valid() {
		return fmt.Errorf("%w: expected a numeric comparison using numbers or absolute local cells, and an RGB fill", ErrConditionalFormatting)
	}
	return nil
}

func (r ConditionalRule) valid() bool {
	if r.Priority != nil && (*r.Priority < 1 || *r.Priority > math.MaxInt32) || !conditionalFillPattern.MatchString(r.Fill) {
		return false
	}
	if !validConditionalOperand(r.Minimum, r.MinimumCell) {
		return false
	}
	switch r.Operator {
	case "between", "notBetween":
		return validConditionalOperand(r.Maximum, r.MaximumCell) &&
			(r.Minimum == nil || r.Maximum == nil || *r.Minimum <= *r.Maximum)
	case "equal", "notEqual", "greaterThan", "greaterThanOrEqual", "lessThan", "lessThanOrEqual":
		return r.Maximum == nil && r.MaximumCell == ""
	default:
		return false
	}
}

func validConditionalOperand(number *float64, cell string) bool {
	if number != nil {
		return cell == "" && !math.IsNaN(*number) && !math.IsInf(*number, 0)
	}
	return canonicalConditionalCell(cell) != ""
}

func canonicalConditionalCell(formula string) string {
	formula = strings.TrimPrefix(formula, "=")
	if !simpleRuleRange.MatchString(formula) {
		return ""
	}
	rect, err := validationRef(formula)
	if err != nil || rect.c1 != rect.c2 || rect.r1 != rect.r2 {
		return ""
	}
	address := absoluteRuleRange(rect)
	if !strings.EqualFold(address, formula) {
		return ""
	}
	return address
}

func conditionalOperand(formula string) (*float64, string) {
	if number, err := strconv.ParseFloat(formula, 64); err == nil {
		return &number, ""
	}
	return nil, canonicalConditionalCell(formula)
}

type nativeConditionalGroup struct {
	start, end, closing int
	ref                 string
	editable            bool
	rules               []nativeConditionalRule
}

type nativeConditionalRule struct {
	start, end int
	priority   int
	style      int
	operator   string
	kind       string
	stopIfTrue bool
	formula    []string
	editable   bool
}

type conditionalSheet struct {
	namespace    string
	insert       int
	groups       []nativeConditionalGroup
	usedPriority map[int]bool
	highest      int
	ambiguous    bool
}

func parseConditionalSheet(source []byte) (conditionalSheet, error) {
	sheet := conditionalSheet{insert: -1, usedPriority: make(map[int]bool)}
	decoder := xml.NewDecoder(bytes.NewReader(source))
	depth := 0
	var group *nativeConditionalGroup
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return sheet, err
		}
		switch element := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				if element.Name.Local != "worksheet" || (element.Name.Space != spreadsheetNamespace && element.Name.Space != strictSpreadsheetNamespace) {
					return sheet, fmt.Errorf("%w: unsupported worksheet namespace", ErrConditionalFormatting)
				}
				sheet.namespace = element.Name.Space
			}
			if depth == 2 && element.Name.Space == sheet.namespace {
				if sheet.insert < 0 && (element.Name.Local == "dataValidations" || afterValidation[element.Name.Local]) {
					sheet.insert = start
				}
				if element.Name.Local == "conditionalFormatting" {
					sheet.groups = append(sheet.groups, nativeConditionalGroup{start: start, editable: true})
					group = &sheet.groups[len(sheet.groups)-1]
					for _, attr := range element.Attr {
						switch {
						case attr.Name.Space == "" && attr.Name.Local == "sqref":
							group.ref = attr.Value
						case isXMLNamespaceAttribute(attr):
						default:
							group.editable = false
						}
					}
				}
			}
			if element.Name.Local == "cfRule" {
				if depth == 3 && group != nil && element.Name.Space == sheet.namespace {
					rule, err := parseNativeConditionalRule(decoder, element, start)
					if err != nil {
						return sheet, err
					}
					group.rules = append(group.rules, rule)
					sheet.registerPriority(rule.priority)
					depth--
				} else {
					for _, attr := range element.Attr {
						if attr.Name.Space == "" && attr.Name.Local == "priority" {
							n, _ := strconv.Atoi(attr.Value)
							sheet.registerPriority(n)
						}
					}
				}
			} else if depth == 3 && group != nil {
				group.editable = false
			}
		case xml.EndElement:
			if depth == 2 && group != nil {
				group.closing, group.end = start, int(decoder.InputOffset())
				group = nil
			}
			if depth == 1 && sheet.insert < 0 {
				sheet.insert = start
			}
			depth--
		}
	}
	if sheet.insert < 0 || sheet.namespace == "" {
		return sheet, fmt.Errorf("%w: incomplete worksheet XML", ErrConditionalFormatting)
	}
	return sheet, nil
}

func (s *conditionalSheet) registerPriority(priority int) {
	if priority < 1 || priority > math.MaxInt32 || s.usedPriority[priority] {
		s.ambiguous = true
		return
	}
	s.usedPriority[priority] = true
	s.highest = max(s.highest, priority)
}

type xmlRuleFormula struct {
	XMLName xml.Name
	Text    string     `xml:",chardata"`
	Extra   []xml.Name `xml:",any"`
	Attrs   []xml.Attr `xml:",any,attr"`
}

func parseNativeConditionalRule(decoder *xml.Decoder, element xml.StartElement, start int) (nativeConditionalRule, error) {
	rule := nativeConditionalRule{start: start, style: -1, editable: true}
	for _, attr := range element.Attr {
		if isXMLNamespaceAttribute(attr) {
			continue
		}
		if attr.Name.Space != "" {
			rule.editable = false
			continue
		}
		switch attr.Name.Local {
		case "type":
			rule.kind = attr.Value
		case "operator":
			rule.operator = attr.Value
		case "priority":
			rule.priority, _ = strconv.Atoi(attr.Value)
		case "dxfId":
			if value, err := strconv.Atoi(attr.Value); err == nil {
				rule.style = value
			}
		case "stopIfTrue":
			rule.stopIfTrue = attr.Value == "1" || attr.Value == "true"
			rule.editable = rule.editable && (attr.Value == "0" || attr.Value == "false")
		case "aboveAverage", "equalAverage", "bottom", "percent", "rank":
			rule.editable = rule.editable && (attr.Value == "0" || attr.Value == "false")
		case "text":
			rule.editable = rule.editable && attr.Value == ""
		default:
			rule.editable = false
		}
	}
	var content struct {
		Children []xmlRuleFormula `xml:",any"`
	}
	if err := decoder.DecodeElement(&content, &element); err != nil {
		return rule, err
	}
	for _, formula := range content.Children {
		if formula.XMLName.Space != element.Name.Space || formula.XMLName.Local != "formula" || len(formula.Extra) != 0 || len(formula.Attrs) != 0 {
			rule.editable = false
		}
		rule.formula = append(rule.formula, formula.Text)
	}
	rule.end = int(decoder.InputOffset())
	rule.editable = rule.editable && rule.kind == "cellIs" && rule.priority > 0 && rule.style >= 0
	return rule, nil
}

func isXMLNamespaceAttribute(attr xml.Attr) bool {
	return attr.Name.Space == "xmlns" || (attr.Name.Space == "" && attr.Name.Local == "xmlns")
}

type differentialStyles struct {
	namespace            string
	start, body, closing int
	end, insert          int
	fills                []string
}

var afterDifferentialStyles = map[string]bool{"tableStyles": true, "colors": true, "extLst": true}

func parseDifferentialStyles(source []byte) (differentialStyles, error) {
	styles := differentialStyles{start: -1, insert: -1}
	decoder := xml.NewDecoder(bytes.NewReader(source))
	depth := 0
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return styles, err
		}
		switch element := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				if element.Name.Local != "styleSheet" || (element.Name.Space != spreadsheetNamespace && element.Name.Space != strictSpreadsheetNamespace) {
					return styles, fmt.Errorf("%w: unsupported style namespace", ErrConditionalFormatting)
				}
				styles.namespace = element.Name.Space
			}
			if depth == 2 && element.Name.Space == styles.namespace {
				if styles.insert < 0 && afterDifferentialStyles[element.Name.Local] {
					styles.insert = start
				}
				if element.Name.Local == "dxfs" {
					if styles.start >= 0 {
						return styles, fmt.Errorf("%w: repeated differential styles", ErrConditionalFormatting)
					}
					styles.start, styles.body = start, int(decoder.InputOffset())
				}
			}
			if depth == 3 && styles.start >= 0 && styles.end == 0 {
				if element.Name.Space != styles.namespace || element.Name.Local != "dxf" {
					return styles, fmt.Errorf("%w: unsupported differential style group", ErrConditionalFormatting)
				}
				fill, err := extractDifferentialFill(decoder, element)
				if err != nil {
					return styles, err
				}
				styles.fills = append(styles.fills, fill)
				depth--
			}
		case xml.EndElement:
			if depth == 2 && styles.start >= 0 && styles.end == 0 {
				styles.closing, styles.end = start, int(decoder.InputOffset())
			}
			if depth == 1 && styles.insert < 0 {
				styles.insert = start
			}
			depth--
		}
	}
	if styles.insert < 0 || styles.namespace == "" {
		return styles, fmt.Errorf("%w: incomplete style XML", ErrConditionalFormatting)
	}
	return styles, nil
}

type differentialComponent struct {
	XMLName  xml.Name
	Attrs    []xml.Attr              `xml:",any,attr"`
	Children []differentialComponent `xml:",any"`
}

func (c differentialComponent) matches(namespace, name string) bool {
	return c.XMLName.Space == namespace && c.XMLName.Local == name
}

func (c differentialComponent) onlyAttribute(name string) string {
	value := ""
	for _, attr := range c.Attrs {
		if isXMLNamespaceAttribute(attr) {
			continue
		}
		if attr.Name.Space != "" || attr.Name.Local != name {
			return ""
		}
		value = attr.Value
	}
	return value
}

func extractDifferentialFill(decoder *xml.Decoder, element xml.StartElement) (string, error) {
	var node differentialComponent
	if err := decoder.DecodeElement(&node, &element); err != nil {
		return "", err
	}
	ns := element.Name.Space
	if len(node.Children) != 1 || !node.Children[0].matches(ns, "fill") {
		return "", nil
	}
	fill := node.Children[0]
	if len(fill.Children) != 1 || !fill.Children[0].matches(ns, "patternFill") {
		return "", nil
	}
	pattern := fill.Children[0]
	kind := pattern.onlyAttribute("patternType")
	if (len(pattern.Attrs) != 0 && kind != "solid") || len(pattern.Children) != 1 || !pattern.Children[0].matches(ns, "bgColor") || len(pattern.Children[0].Children) != 0 {
		return "", nil
	}
	color := strings.ToUpper(pattern.Children[0].onlyAttribute("rgb"))
	if !strings.HasPrefix(color, "FF") || !conditionalFillPattern.MatchString("#"+color[2:]) {
		return "", nil
	}
	return "#" + color[2:], nil
}

func (s differentialStyles) withFill(source []byte, color string) ([]byte, int) {
	color = strings.ToUpper(color)
	for i, existing := range s.fills {
		if existing == color {
			return source, i
		}
	}
	// Native differential fills use bgColor so Calc and Excel read the same fill.
	style := fmt.Sprintf(`<dxf xmlns="%s"><fill><patternFill patternType="solid"><bgColor rgb="FF%s"/></patternFill></fill></dxf>`, s.namespace, color[1:])
	count := len(s.fills) + 1
	if s.start < 0 {
		container := fmt.Sprintf(`<dxfs xmlns="%s" count="%d">%s</dxfs>`, s.namespace, count, style)
		return replaceValidationBytes(source, s.insert, s.insert, []byte(container)), count - 1
	}
	startTag := validationCountAttribute.ReplaceAll(source[s.start:s.body], nil)
	if bytes.HasSuffix(startTag, []byte("/>")) {
		name := strings.FieldsFunc(string(startTag[1:]), func(r rune) bool {
			return r == '/' || r == '>' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
		})[0]
		group := fmt.Sprintf(`%s count="%d">%s</%s>`, startTag[:len(startTag)-2], count, style, name)
		return replaceValidationBytes(source, s.start, s.end, []byte(group)), count - 1
	}
	group := fmt.Appendf(nil, `%s count="%d">`, startTag[:len(startTag)-1], count)
	group = append(group, source[s.body:s.closing]...)
	group = append(group, style...)
	group = append(group, source[s.closing:s.end]...)
	return replaceValidationBytes(source, s.start, s.end, group), count - 1
}

func (rule nativeConditionalRule) editableRule(group nativeConditionalGroup, fills []string) *EditableConditionalRule {
	if !group.editable || !rule.editable || rule.style < 0 || rule.style >= len(fills) || len(rule.formula) < 1 || len(rule.formula) > 2 {
		return nil
	}
	if _, err := validationRef(group.ref); err != nil {
		return nil
	}
	result := EditableConditionalRule{Range: group.ref, ExistingPriority: rule.priority, ConditionalRule: ConditionalRule{Operator: rule.operator, Fill: fills[rule.style]}}
	result.Minimum, result.MinimumCell = conditionalOperand(rule.formula[0])
	if len(rule.formula) == 2 {
		result.Maximum, result.MaximumCell = conditionalOperand(rule.formula[1])
		if result.Maximum == nil && result.MaximumCell == "" {
			return nil
		}
	}
	if !result.valid() {
		return nil
	}
	return &result
}

func replaceConditionalRule(content []byte, op Operation) ([]byte, error) {
	parts, sheetPath, stylePath, err := conditionalPackageParts(content, op.Sheet)
	if err != nil {
		return nil, err
	}
	worksheet, err := readWorksheetForValidation(parts[sheetPath])
	if err != nil {
		return nil, err
	}
	styleXML, err := readWorksheetForValidation(parts[stylePath])
	if err != nil {
		return nil, err
	}
	sheet, err := parseConditionalSheet(worksheet)
	if err != nil {
		return nil, err
	}
	styles, err := parseDifferentialStyles(styleXML)
	if err != nil {
		return nil, err
	}
	if sheet.ambiguous {
		return nil, fmt.Errorf("%w: existing worksheet priorities are ambiguous", ErrConditionalFormatting)
	}
	target, _ := validationRef(op.Range)
	var targetGroup *nativeConditionalGroup
	var targetRule *nativeConditionalRule
	for _, group := range sheet.groups {
		region, err := validationRef(group.ref)
		if err != nil || region != target {
			continue
		}
		if targetGroup != nil {
			return nil, fmt.Errorf("%w: repeated rules covering the same range", ErrConditionalFormatting)
		}
		targetGroup = &group
		for _, rule := range group.rules {
			if op.RulePriority != nil && rule.priority == *op.RulePriority {
				targetRule = &rule
			}
		}
	}
	if op.RulePriority != nil && (targetRule == nil || targetRule.editableRule(*targetGroup, styles.fills) == nil) {
		return nil, fmt.Errorf("%w: no editable rule matches this range and priority", ErrConditionalFormatting)
	}
	if op.Type == "delete_conditional_format" {
		start, end := targetRule.start, targetRule.end
		if len(targetGroup.rules) == 1 {
			start, end = targetGroup.start, targetGroup.end
		}
		return replaceZIPParts(content, map[string][]byte{sheetPath: replaceValidationBytes(worksheet, start, end, nil)})
	}
	if targetGroup != nil && (!targetGroup.editable || targetGroup.closing <= targetGroup.start) {
		return nil, fmt.Errorf("%w: worksheet rule group is read-only", ErrConditionalFormatting)
	}

	priority := sheet.highest + 1
	if targetRule != nil {
		priority = targetRule.priority
	}
	if op.Conditional.Priority != nil {
		priority = *op.Conditional.Priority
	}
	if priority > math.MaxInt32 || (sheet.usedPriority[priority] && (targetRule == nil || targetRule.priority != priority)) {
		return nil, fmt.Errorf("%w: priority is in use or unavailable", ErrConditionalFormatting)
	}
	updatedStyles, styleID := styles.withFill(styleXML, op.Conditional.Fill)
	replacement := encodeConditionalRule(sheet.namespace, *op.Conditional, priority, styleID)
	start, end := sheet.insert, sheet.insert
	if targetRule != nil {
		start, end = targetRule.start, targetRule.end
	} else if targetGroup != nil {
		start, end = targetGroup.closing, targetGroup.closing
	} else {
		ref := canonicalValidationRef(target)
		replacement = fmt.Appendf(nil, `<conditionalFormatting xmlns="%s" sqref="%s">%s</conditionalFormatting>`, sheet.namespace, ref, replacement)
	}
	updates := map[string][]byte{sheetPath: replaceValidationBytes(worksheet, start, end, replacement)}
	if !bytes.Equal(styleXML, updatedStyles) {
		updates[stylePath] = updatedStyles
	}
	return replaceZIPParts(content, updates)
}

func encodeConditionalRule(namespace string, rule ConditionalRule, priority, styleID int) []byte {
	operand := func(number *float64, cell string) string {
		if number != nil {
			return strconv.FormatFloat(*number, 'g', -1, 64)
		}
		return canonicalConditionalCell(cell)
	}
	raw := fmt.Appendf(nil, `<cfRule xmlns="%s" type="cellIs" operator="%s" priority="%d" dxfId="%d"><formula>%s</formula>`, namespace, rule.Operator, priority, styleID, operand(rule.Minimum, rule.MinimumCell))
	if rule.Maximum != nil || rule.MaximumCell != "" {
		raw = fmt.Appendf(raw, "<formula>%s</formula>", operand(rule.Maximum, rule.MaximumCell))
	}
	return append(raw, "</cfRule>"...)
}

func conditionalPackageParts(content []byte, sheetName string) (map[string]*zip.File, string, string, error) {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, "", "", err
	}
	parts := make(map[string]*zip.File, len(archive.File))
	for _, part := range archive.File {
		parts[part.Name] = part
	}
	workbook, err := readPackageXML[workbookPackage](parts, "xl/workbook.xml")
	if err != nil {
		return nil, "", "", err
	}
	relationships, err := readPackageXML[packageRelationships](parts, "xl/_rels/workbook.xml.rels")
	if err != nil {
		return nil, "", "", err
	}
	sheetPath, stylePath := conditionalPartPaths(workbook, relationships, sheetName)
	if parts[sheetPath] == nil || parts[stylePath] == nil {
		return nil, "", "", fmt.Errorf("%w: worksheet or style part is unavailable", ErrConditionalFormatting)
	}
	return parts, sheetPath, stylePath, nil
}

func conditionalPartPaths(workbook workbookPackage, relationships packageRelationships, sheetName string) (string, string) {
	var sheetPath, stylePath string
	for _, sheet := range workbook.Sheets {
		if sheet.Name == sheetName {
			sheetPath = resolvePackageTarget("xl/workbook.xml", relationshipTarget(relationships, sheet.RID))
		}
	}
	for _, relation := range relationships.Items {
		if strings.HasSuffix(relation.Type, "/styles") {
			stylePath = resolvePackageTarget("xl/workbook.xml", relation.Target)
		}
	}
	return sheetPath, stylePath
}

// Existing rules are read from the same worksheet and style parts used for
// writes. The rendered preview keeps its established Excelize read contract.
func (s *Session) conditionalPreviewParts(sheetName string) (conditionalSheet, []byte) {
	var workbook workbookPackage
	var relationships packageRelationships
	if !s.loadConditionalPackageXML("xl/workbook.xml", &workbook) ||
		!s.loadConditionalPackageXML("xl/_rels/workbook.xml.rels", &relationships) {
		return conditionalSheet{}, nil
	}
	sheetPath, stylePath := conditionalPartPaths(workbook, relationships, sheetName)
	worksheet := s.conditionalPackageBytes(sheetPath)
	if worksheet == nil {
		return conditionalSheet{}, nil
	}
	parsed, err := parseConditionalSheet(worksheet)
	if err != nil || parsed.ambiguous {
		return conditionalSheet{}, nil
	}
	return parsed, s.conditionalPackageBytes(stylePath)
}

func (sheet conditionalSheet) previewRules() map[string][]nativeConditionalRule {
	// GetConditionalFormats skips XML types absent from Excelize's extractors
	// and appends extended icons separately. Keep the standard indexes aligned.
	result := make(map[string][]nativeConditionalRule)
	for _, group := range sheet.groups {
		if _, repeated := result[group.ref]; repeated {
			result[group.ref] = nil
			continue
		}
		result[group.ref] = []nativeConditionalRule{}
		for _, rule := range group.rules {
			switch rule.kind {
			case "cellIs", "timePeriod", "containsText", "notContainsText", "beginsWith", "endsWith", "top10", "aboveAverage",
				"duplicateValues", "uniqueValues", "containsBlanks", "notContainsBlanks", "containsErrors", "notContainsErrors",
				"colorScale", "dataBar", "expression", "iconSet":
				result[group.ref] = append(result[group.ref], rule)
			}
		}
	}
	return result
}

func (sheet conditionalSheet) editableRules(styles []byte, target validationRect) []EditableConditionalRule {
	if styles == nil {
		return nil
	}
	fills, err := parseDifferentialStyles(styles)
	if err != nil {
		return nil
	}
	result := make([]EditableConditionalRule, 0)
	for _, group := range sheet.groups {
		region, err := validationRef(group.ref)
		if err != nil || !region.intersects(target) {
			continue
		}
		for _, rule := range group.rules {
			if editable := rule.editableRule(group, fills.fills); editable != nil {
				result = append(result, *editable)
			}
		}
	}
	return result
}

func (s *Session) loadConditionalPackageXML(path string, target any) bool {
	data := s.conditionalPackageBytes(path)
	return data != nil && xml.Unmarshal(data, target) == nil
}

func (s *Session) conditionalPackageBytes(path string) []byte {
	part, ok := s.file.Pkg.Load(path)
	if !ok {
		return nil
	}
	data, _ := part.([]byte)
	return data
}
