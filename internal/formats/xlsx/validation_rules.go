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
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"
)

var ErrDataValidation = errors.New("data validation rejected")

type ValidationRule struct {
	Type        string   `json:"type" jsonschema:"list, whole, or decimal"`
	SourceName  string   `json:"sourceName,omitempty" jsonschema:"Existing name in the rule worksheet or workbook scope, referring to one absolute local row or column"`
	SourceRange string   `json:"sourceRange,omitempty" jsonschema:"Same-sheet absolute row or column source for a dropdown"`
	Options     []string `json:"options,omitempty" jsonschema:"Literal allowed values for a dropdown"`
	Operator    string   `json:"operator,omitempty" jsonschema:"between, notBetween, equal, notEqual, greaterThan, greaterThanOrEqual, lessThan, or lessThanOrEqual"`
	Minimum     *float64 `json:"minimum,omitempty" jsonschema:"First literal numeric operand; use minimum or minimumCell for numeric rules"`
	Maximum     *float64 `json:"maximum,omitempty" jsonschema:"Second numeric operand for between and notBetween"`
	MinimumCell string   `json:"minimumCell,omitempty" jsonschema:"Absolute cell on the rule worksheet in place of the first numeric operand"`
	MaximumCell string   `json:"maximumCell,omitempty" jsonschema:"Absolute cell on the rule worksheet in place of the second numeric operand"`
	AllowBlank  bool     `json:"allowBlank,omitempty"`

	sourceNameScope string
}

func isValidationOperation(kind string) bool {
	return kind == "set_data_validation" || kind == "delete_data_validation"
}

func validateRuleOperation(op Operation) error {
	if _, _, _, _, err := parseRange(op.Range); err != nil {
		return err
	}
	if op.Type == "delete_data_validation" {
		if op.Validation != nil {
			return fmt.Errorf("%w: deletion does not accept a replacement rule", ErrDataValidation)
		}
		return nil
	}
	if op.Validation == nil {
		return fmt.Errorf("%w: validation rule is required", ErrDataValidation)
	}
	return op.Validation.validate()
}

func (r ValidationRule) validate() error {
	switch r.Type {
	case "list":
		sources := 0
		for _, selected := range []bool{len(r.Options) > 0, r.SourceRange != "", r.SourceName != ""} {
			if selected {
				sources++
			}
		}
		if sources != 1 || r.Operator != "" || r.Minimum != nil || r.Maximum != nil || r.hasReferencedBounds() {
			return fmt.Errorf("%w: expected dropdown options, one source range, or one workbook name", ErrDataValidation)
		}
		if r.SourceName != "" {
			if !validValidationSourceName(r.SourceName) {
				return fmt.Errorf("%w: invalid dropdown source name", ErrDataValidation)
			}
			return nil
		}
		if r.SourceRange != "" {
			source, err := validationRef(r.SourceRange)
			if err != nil || !simpleRuleRange.MatchString(r.SourceRange) || source.dropdownSourceLength() == 0 {
				return fmt.Errorf("%w: dropdown source must be one row or column of up to 100 local cells", ErrDataValidation)
			}
			return nil
		}
		for _, option := range r.Options {
			if option == "" || strings.TrimSpace(option) != option || strings.ContainsAny(option, `,"`) || strings.IndexFunc(option, unicode.IsControl) >= 0 {
				return fmt.Errorf("%w: dropdown options must be trimmed text without commas, quotes, or control characters", ErrDataValidation)
			}
		}
		if len(utf16.Encode([]rune(strings.Join(r.Options, ",")))) > 255 {
			return fmt.Errorf("%w: a dropdown list is limited to 255 UTF-16 units", ErrDataValidation)
		}
	case "whole", "decimal":
		switch r.Operator {
		case "between", "notBetween", "equal", "notEqual", "greaterThan", "greaterThanOrEqual", "lessThan", "lessThanOrEqual":
		default:
			return fmt.Errorf("%w: unknown numeric operator", ErrDataValidation)
		}
		expectsMaximum := r.Operator == "between" || r.Operator == "notBetween"
		if len(r.Options) != 0 || r.SourceRange != "" || r.SourceName != "" ||
			!validConditionalOperand(r.Minimum, r.MinimumCell) || (r.Maximum != nil || r.MaximumCell != "") != expectsMaximum ||
			expectsMaximum && !validConditionalOperand(r.Maximum, r.MaximumCell) {
			return fmt.Errorf("%w: numeric operands do not match the operator", ErrDataValidation)
		}
		if !r.hasReferencedBounds() {
			if r.Type == "whole" && (math.Trunc(*r.Minimum) != *r.Minimum || r.Maximum != nil && math.Trunc(*r.Maximum) != *r.Maximum) ||
				r.Maximum != nil && *r.Maximum < *r.Minimum {
				return fmt.Errorf("%w: invalid numeric operands", ErrDataValidation)
			}
		}
	default:
		return fmt.Errorf("%w: unknown validation rule type", ErrDataValidation)
	}
	return nil
}

type validationRect struct{ c1, r1, c2, r2 int }

func validationRef(value string) (validationRect, error) {
	first, last, found := strings.Cut(strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(value)), "$", ""), ":")
	if !found {
		last = first
	}
	c1, r1, err1 := excelize.CellNameToCoordinates(first)
	c2, r2, err2 := excelize.CellNameToCoordinates(last)
	if err1 != nil || err2 != nil || c1 > c2 || r1 > r2 {
		return validationRect{}, fmt.Errorf("invalid worksheet range %q", value)
	}
	return validationRect{c1, r1, c2, r2}, nil
}

func canonicalValidationRef(rect validationRect) string {
	first, _ := excelize.CoordinatesToCellName(rect.c1, rect.r1)
	last, _ := excelize.CoordinatesToCellName(rect.c2, rect.r2)
	if first == last {
		return first
	}
	return first + ":" + last
}

func (r validationRect) intersects(other validationRect) bool {
	return r.c1 <= other.c2 && r.c2 >= other.c1 && r.r1 <= other.r2 && r.r2 >= other.r1
}

func (r validationRect) dropdownSourceLength() int {
	columns, rows := r.c2-r.c1+1, r.r2-r.r1+1
	if columns > 1 && rows > 1 || columns*rows > 100 {
		return 0
	}
	return columns * rows
}

func (s *Session) replaceValidationRule(content []byte, op Operation) ([]byte, error) {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, err
	}
	parts := make(map[string]*zip.File, len(archive.File))
	for _, part := range archive.File {
		parts[part.Name] = part
	}
	workbook, err := readPackageXML[workbookPackage](parts, "xl/workbook.xml")
	if err != nil {
		return nil, err
	}
	relationships, err := readPackageXML[packageRelationships](parts, "xl/_rels/workbook.xml.rels")
	if err != nil {
		return nil, err
	}
	for _, sheet := range workbook.Sheets {
		if sheet.Name != op.Sheet {
			continue
		}
		name := resolvePackageTarget("xl/workbook.xml", relationshipTarget(relationships, sheet.RID))
		worksheet, err := readWorksheetForValidation(parts[name])
		if err != nil {
			return nil, err
		}
		updated, err := patchValidationWorksheet(worksheet, op, namedValidationSources(s.file))
		if err != nil {
			return nil, err
		}
		if bytes.Equal(updated, worksheet) {
			return content, nil
		}
		return replaceZIPParts(content, map[string][]byte{name: updated})
	}
	return nil, fmt.Errorf("worksheet package is missing %q", op.Sheet)
}

func readWorksheetForValidation(part *zip.File) ([]byte, error) {
	if part == nil || part.UncompressedSize64 > maxWorkbookPartBytes {
		return nil, fmt.Errorf("worksheet package is missing or too large")
	}
	reader, err := part.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, maxWorkbookPartBytes+1))
	if len(data) > maxWorkbookPartBytes {
		return nil, fmt.Errorf("worksheet part exceeds package limit")
	}
	return data, err
}

type nativeValidation struct {
	start, end int
	ref        string
	editable   bool
}

type validationContainer struct {
	start, body, endBody, end int
	count                     int
	selfClosing               bool
	rules                     []nativeValidation
}

var validationCountAttribute = regexp.MustCompile(`\s+count\s*=\s*(?:"[^"]*"|'[^']*')`)

// Standard dataValidations are ordered after conditionalFormatting and before
// hyperlinks and later worksheet features. Extended rules stay byte-identical.
var afterValidation = map[string]bool{
	"hyperlinks": true, "printOptions": true, "pageMargins": true, "pageSetup": true, "headerFooter": true,
	"rowBreaks": true, "colBreaks": true, "customProperties": true, "cellWatches": true, "ignoredErrors": true,
	"smartTags": true, "drawing": true, "legacyDrawing": true, "legacyDrawingHF": true, "picture": true,
	"oleObjects": true, "controls": true, "webPublishItems": true, "tableParts": true, "extLst": true,
}

func patchValidationWorksheet(source []byte, op Operation, names validationNames) ([]byte, error) {
	target, _ := validationRef(op.Range)
	var container *validationContainer
	var namespace string
	insert := -1
	decoder := xml.NewDecoder(bytes.NewReader(source))
	depth := 0
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch element := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				if element.Name.Local != "worksheet" || (element.Name.Space != spreadsheetNamespace && element.Name.Space != strictSpreadsheetNamespace) {
					return nil, fmt.Errorf("unsupported worksheet namespace")
				}
				namespace = element.Name.Space
			}
			depth++
			if element.Name.Local == "dataValidations" && (depth != 2 || element.Name.Space != namespace) {
				return nil, fmt.Errorf("%w: extended validation rules are preserved; editing this sheet is unavailable", ErrDataValidation)
			}
			if depth == 2 && element.Name.Space == namespace {
				if afterValidation[element.Name.Local] && insert < 0 {
					insert = start
				}
				if element.Name.Local == "dataValidations" {
					if container != nil {
						return nil, fmt.Errorf("%w: repeated worksheet validation groups", ErrDataValidation)
					}
					body := int(decoder.InputOffset())
					container = &validationContainer{start: start, body: body, selfClosing: bytes.HasSuffix(source[start:body], []byte("/>"))}
				}
			}
			if depth == 3 && container != nil && container.end == 0 {
				if element.Name.Space != namespace || element.Name.Local != "dataValidation" {
					return nil, fmt.Errorf("%w: unrecognized validation element", ErrDataValidation)
				}
				rule, err := readNativeValidation(decoder, element, start, op.Sheet, names)
				if err != nil {
					return nil, err
				}
				container.rules = append(container.rules, rule)
				depth--
			}
		case xml.EndElement:
			if depth == 2 && container != nil && container.end == 0 && element.Name.Local == "dataValidations" {
				container.endBody, container.end = start, int(decoder.InputOffset())
			}
			if depth == 1 && insert < 0 {
				insert = start
			}
			depth--
		}
	}
	if insert < 0 || namespace == "" {
		return nil, fmt.Errorf("incomplete worksheet XML")
	}
	found := -1
	if container != nil {
		container.count = len(container.rules)
		for i, rule := range container.rules {
			ranges := strings.Fields(rule.ref)
			if len(ranges) == 0 {
				return nil, fmt.Errorf("%w: ambiguous worksheet validation reference", ErrDataValidation)
			}
			for _, ref := range ranges {
				existing, err := validationRef(ref)
				if err != nil {
					return nil, fmt.Errorf("%w: unknown worksheet validation reference", ErrDataValidation)
				}
				if !existing.intersects(target) {
					continue
				}
				if existing != target || len(ranges) != 1 || !rule.editable || found >= 0 {
					return nil, fmt.Errorf("%w: overlaps an existing rule that cannot be edited", ErrDataValidation)
				}
				found = i
			}
		}
	}
	if op.Type == "delete_data_validation" && found < 0 {
		return nil, fmt.Errorf("%w: no editable rule matches this range", ErrDataValidation)
	}
	var replacement []byte
	if op.Validation != nil {
		var err error
		replacement, err = encodeNativeValidation(namespace, op.Range, *op.Validation)
		if err != nil {
			return nil, err
		}
	}
	if container == nil {
		return replaceValidationBytes(source, insert, insert, joinValidationGroup(namespace, replacement)), nil
	}
	if found >= 0 && len(replacement) > 0 {
		rule := container.rules[found]
		return replaceValidationBytes(source, rule.start, rule.end, replacement), nil
	}
	// Only count changes. Preserve existing attributes, prefixes and sibling rules.
	if container.selfClosing {
		return nil, fmt.Errorf("%w: unsupported empty validation group", ErrDataValidation)
	}
	startTag := validationCountAttribute.ReplaceAll(source[container.start:container.body], nil)
	endBuffer := bytes.NewBuffer(append([]byte(nil), startTag[:len(startTag)-1]...))
	count := container.count + 1
	body := source[container.body:container.endBody]
	if found >= 0 {
		count = container.count - 1
		if count == 0 {
			return replaceValidationBytes(source, container.start, container.end, nil), nil
		}
		rule := container.rules[found]
		body = replaceValidationBytes(body, rule.start-container.body, rule.end-container.body, nil)
	}
	fmt.Fprintf(endBuffer, ` count="%d">`, count)
	endBuffer.Write(body)
	endBuffer.Write(replacement)
	endBuffer.Write(source[container.endBody:container.end])
	return replaceValidationBytes(source, container.start, container.end, endBuffer.Bytes()), nil
}

func readNativeValidation(decoder *xml.Decoder, element xml.StartElement, start int, sheet string, names validationNames) (nativeValidation, error) {
	rule := nativeValidation{start: start, editable: true}
	var fields struct {
		Children []struct {
			XMLName    xml.Name
			Text       string                       `xml:",chardata"`
			Extra      []struct{ XMLName xml.Name } `xml:",any"`
			Attributes []xml.Attr                   `xml:",any,attr"`
		} `xml:",any"`
	}
	if err := decoder.DecodeElement(&fields, &element); err != nil {
		return nativeValidation{}, err
	}
	var kind, operator string
	for _, attribute := range element.Attr {
		if attribute.Name.Space != "" && attribute.Name.Space != "xmlns" {
			rule.editable = false
			continue
		}
		switch attribute.Name.Local {
		case "sqref":
			rule.ref = attribute.Value
		case "type":
			kind = attribute.Value
		case "operator":
			operator = attribute.Value
		case "errorStyle":
			rule.editable = rule.editable && (attribute.Value == "" || attribute.Value == "stop")
		case "allowBlank", "showDropDown", "showInputMessage", "showErrorMessage", "xmlns":
		default:
			rule.editable = false
		}
	}
	rule.end = int(decoder.InputOffset())
	formulas := make(map[string]string)
	for _, child := range fields.Children {
		_, repeated := formulas[child.XMLName.Local]
		if child.XMLName.Space != element.Name.Space || (child.XMLName.Local != "formula1" && child.XMLName.Local != "formula2") ||
			len(child.Extra) != 0 || len(child.Attributes) != 0 || repeated {
			rule.editable = false
			continue
		}
		formulas[child.XMLName.Local] = child.Text
	}
	parsed := parseSupportedValidation(kind, operator, formulas["formula1"], formulas["formula2"], false)
	rule.editable = rule.editable && parsed != nil
	if parsed != nil && parsed.SourceName != "" {
		_, err := resolveRuleSource(sheet, *parsed, names)
		rule.editable = rule.editable && err == nil
	}
	return rule, nil
}

func encodeNativeValidation(namespace, ref string, rule ValidationRule) ([]byte, error) {
	rect, _ := validationRef(ref)
	ref = canonicalValidationRef(rect)
	node := struct {
		XMLName    xml.Name `xml:"dataValidation"`
		Namespace  string   `xml:"xmlns,attr"`
		Ref        string   `xml:"sqref,attr"`
		Type       string   `xml:"type,attr"`
		Operator   string   `xml:"operator,attr,omitempty"`
		AllowBlank bool     `xml:"allowBlank,attr"`
		ShowError  bool     `xml:"showErrorMessage,attr"`
		ErrorStyle string   `xml:"errorStyle,attr"`
		Formula1   string   `xml:"formula1"`
		Formula2   string   `xml:"formula2,omitempty"`
	}{Namespace: namespace, Ref: ref, Type: rule.Type, Operator: rule.Operator, AllowBlank: rule.AllowBlank, ShowError: true, ErrorStyle: "stop"}
	if rule.Type == "list" {
		if rule.SourceName != "" {
			node.Formula1 = rule.SourceName
		} else if rule.SourceRange != "" {
			rect, _ := validationRef(rule.SourceRange)
			node.Formula1 = absoluteRuleRange(rect)
		} else {
			node.Formula1 = `"` + strings.Join(rule.Options, ",") + `"`
		}
	} else {
		node.Formula1 = numericValidationFormula(rule.Minimum, rule.MinimumCell)
		node.Formula2 = numericValidationFormula(rule.Maximum, rule.MaximumCell)
	}
	encoded, err := xml.Marshal(node)
	// Excelize keeps formula inner XML. Quotes are legal literal characters in
	// element text, and writing them directly avoids a second entity decode.
	encoded = bytes.ReplaceAll(encoded, []byte("&#34;"), []byte(`"`))
	return bytes.ReplaceAll(encoded, []byte("&#39;"), []byte("'")), err
}

func joinValidationGroup(namespace string, rule []byte) []byte {
	return append(append([]byte(`<dataValidations xmlns="`+namespace+`" count="1">`), rule...), []byte("</dataValidations>")...)
}

func replaceValidationBytes(source []byte, start, end int, replacement []byte) []byte {
	result := make([]byte, 0, len(source)-(end-start)+len(replacement))
	result = append(result, source[:start]...)
	result = append(result, replacement...)
	return append(result, source[end:]...)
}

var simpleRuleRange = regexp.MustCompile(`(?i)^\$?[A-Z]{1,3}\$?[1-9][0-9]*(?::\$?[A-Z]{1,3}\$?[1-9][0-9]*)?$`)

func absoluteRuleRange(rect validationRect) string {
	first, _ := excelize.CoordinatesToCellName(rect.c1, rect.r1, true)
	last, _ := excelize.CoordinatesToCellName(rect.c2, rect.r2, true)
	if first == last {
		return first
	}
	return first + ":" + last
}

func parseSupportedValidation(kind, operator, first, second string, allowBlank bool) *ValidationRule {
	// Calc writes a zero second operand and a default operator for list rules.
	plainList := operator == "" && second == ""
	calcList := operator == "between" && second == "0"
	if kind == "list" && (plainList || calcList) {
		candidate := strings.TrimPrefix(first, "=")
		if validValidationSourceName(candidate) {
			return &ValidationRule{Type: kind, SourceName: candidate, AllowBlank: allowBlank}
		}
		if scope, name, qualified := splitValidationSheetReference(first); qualified && validValidationSourceName(name) {
			return &ValidationRule{Type: kind, SourceName: name, AllowBlank: allowBlank, sourceNameScope: scope}
		}
		if simpleRuleRange.MatchString(candidate) {
			rect, err := validationRef(candidate)
			if err == nil && strings.EqualFold(absoluteRuleRange(rect), candidate) {
				rule := ValidationRule{Type: kind, SourceRange: candidate, AllowBlank: allowBlank}
				if rule.validate() == nil {
					return &rule
				}
			}
		}
		second = ""
	}
	// With one comparison operand, Calc also serializes an unused zero.
	// Between and notBetween still use both numbers, including a real zero.
	if (kind == "whole" || kind == "decimal") && operator != "" && operator != "between" && operator != "notBetween" && second == "0" {
		second = ""
	}
	return nativeValidationRule(kind, operator, first, second, allowBlank)
}

func nativeValidationRule(kind, operator, first, second string, allowBlank bool) *ValidationRule {
	rule := ValidationRule{Type: kind, AllowBlank: allowBlank}
	switch kind {
	case "list":
		if len(first) < 2 || first[0] != '"' || first[len(first)-1] != '"' || second != "" {
			return nil
		}
		rule.Options = strings.Split(first[1:len(first)-1], ",")
	case "whole", "decimal":
		rule.Operator = operator
		if operator == "" {
			rule.Operator = "between"
		}
		rule.Minimum, rule.MinimumCell = conditionalOperand(first)
		rule.Maximum, rule.MaximumCell = conditionalOperand(second)
		if second != "" && rule.Maximum == nil && rule.MaximumCell == "" {
			return nil
		}
	default:
		return nil
	}
	if rule.validate() != nil {
		return nil
	}
	return &rule
}

type applicableValidation struct {
	rectangle validationRect
	source    *validationSource
	rule      ValidationRule
}

type validationUpdate struct {
	change  CellChange
	address validationRect
}

func (s *Session) validateDataEntries(operations []Operation) error {
	var dataOperations []Operation
	changedSheets := make(map[string]bool)
	for _, op := range operations {
		if op.Type == "set_cell" || op.Type == "set_formula" || op.Type == "paste_range" {
			dataOperations = append(dataOperations, op)
			changedSheets[op.Sheet] = true
		}
	}
	if len(dataOperations) == 0 {
		return nil
	}
	names := namedValidationSources(s.file)
	namedSourceChanged := false
	for _, named := range names {
		if changedSheets[named.source.sheet] {
			namedSourceChanged = true
			break
		}
	}
	sheets := s.file.GetSheetList()
	rulesBySheet := make(map[string][]applicableValidation)
	needed := make(map[string]bool)
	for _, sheet := range sheets {
		if !changedSheets[sheet] && !namedSourceChanged {
			continue
		}
		rules, err := s.activeValidationRules(sheet, names)
		if err != nil {
			return err
		}
		if len(rules) == 0 {
			continue
		}
		rulesBySheet[sheet], needed[sheet] = rules, true
		for _, entry := range rules {
			if entry.source != nil {
				needed[entry.source.sheet] = true
			}
		}
	}
	if len(rulesBySheet) == 0 {
		return nil
	}
	updates := make(map[string][]validationUpdate)
	prospective := make(map[string]map[string]CellChange)
	for _, op := range dataOperations {
		if !needed[op.Sheet] {
			continue
		}
		changes, err := s.operationChanges(op)
		if err != nil {
			return err
		}
		if prospective[op.Sheet] == nil {
			prospective[op.Sheet] = make(map[string]CellChange)
		}
		for _, change := range changes {
			address, err := validationRef(change.Cell)
			if err != nil {
				return err
			}
			updates[op.Sheet] = append(updates[op.Sheet], validationUpdate{change, address})
			prospective[op.Sheet][canonicalValidationRef(address)] = change
		}
	}
	options := make(map[validationSource][]string)
	for _, sheet := range sheets {
		for _, entry := range rulesBySheet[sheet] {
			rule := entry.rule
			targetChanged := false
			for _, input := range updates[sheet] {
				if entry.rectangle.intersects(input.address) {
					targetChanged = true
					break
				}
			}
			if entry.source != nil {
				source := *entry.source
				sourceChanged := validationSourceChanged(source, updates)
				if !targetChanged && !sourceChanged {
					continue
				}
				if _, found := options[source]; !found {
					before, err := s.readRuleSource(source.sheet, source.rect, nil)
					if errors.Is(err, errRangeListCellUnsupported) {
						// Preserve imported lists based on already-unsupported cells.
						options[source] = nil
						continue
					}
					if err != nil {
						return err
					}
					if sourceChanged {
						before, err = s.readRuleSource(source.sheet, source.rect, prospective[source.sheet])
						if err != nil {
							return fmt.Errorf("%w: %v", ErrDataValidation, err)
						}
					}
					options[source] = before
				}
				if options[source] == nil {
					continue
				}
				rule.Options = options[source]
			}
			if rule.hasReferencedBounds() {
				if !targetChanged {
					continue
				}
				var err error
				rule, err = s.resolveValidationNumericBounds(sheet, entry.rectangle, rule, prospective[sheet])
				if err != nil {
					return err
				}
			}
			for _, input := range updates[sheet] {
				if entry.rectangle.intersects(input.address) && !rule.accepts(input.change) {
					return fmt.Errorf("%w: %s!%s does not match the saved rule", ErrDataValidation, sheet, input.change.Cell)
				}
			}
		}
	}
	return nil
}

func validationSourceChanged(source validationSource, updates map[string][]validationUpdate) bool {
	for _, input := range updates[source.sheet] {
		if source.rect.intersects(input.address) {
			return true
		}
	}
	return false
}

func (s *Session) activeValidationRules(sheet string, names validationNames) ([]applicableValidation, error) {
	values, err := s.readableDataValidations(sheet)
	if err != nil {
		return nil, fmt.Errorf("read existing data validation: %w", err)
	}
	var rules []applicableValidation
	for _, value := range values {
		if !value.ShowErrorMessage || (value.ErrorStyle != nil && *value.ErrorStyle != "" && *value.ErrorStyle != "stop") {
			continue
		}
		var rule *ValidationRule
		if value.Type == "date" {
			rule = nativeDateValidation(value.Operator, value.Formula1, value.Formula2, value.AllowBlank)
		} else {
			rule = parseSupportedValidation(value.Type, value.Operator, value.Formula1, value.Formula2, value.AllowBlank)
		}
		if rule == nil {
			continue
		}
		var source *validationSource
		if rule.SourceRange != "" || rule.SourceName != "" {
			resolved, err := resolveRuleSource(sheet, *rule, names)
			if err != nil {
				continue
			}
			source = &resolved
		}
		for _, ref := range strings.Fields(value.Sqref) {
			rectangle, err := validationRef(ref)
			if err != nil || source != nil && source.sheet == sheet && rectangle.intersects(source.rect) {
				continue
			}
			rules = append(rules, applicableValidation{rectangle: rectangle, source: source, rule: *rule})
		}
	}
	return rules, nil
}

var errRangeListCellUnsupported = errors.New("dropdown source cell is unsupported")

func (s *Session) readRuleSource(sheet string, source validationRect, changes map[string]CellChange) ([]string, error) {
	length := source.dropdownSourceLength()
	if length == 0 {
		return nil, errRangeListCellUnsupported
	}
	width := source.c2 - source.c1 + 1
	values := make([]string, 0, length)
	for offset := range length {
		cell, _ := excelize.CoordinatesToCellName(source.c1+offset%width, source.r1+offset/width)
		var value string
		if change, changed := changes[cell]; changed {
			if change.Formula != "" {
				return nil, fmt.Errorf("%w: %s cannot contain a formula", errRangeListCellUnsupported, cell)
			}
			switch typed := change.Value.(type) {
			case nil:
			case string, float64, float32, int, int64, bool:
				value = fmt.Sprint(typed)
			default:
				return nil, fmt.Errorf("%w: %s must contain a stored text, number or boolean value", errRangeListCellUnsupported, cell)
			}
		} else {
			kind, err := s.file.GetCellType(sheet, cell)
			if err != nil {
				return nil, err
			}
			value, err = s.file.GetCellValue(sheet, cell, excelize.Options{RawCellValue: true})
			if err != nil {
				return nil, err
			}
			formula, err := s.file.GetCellFormula(sheet, cell)
			if err != nil {
				return nil, err
			}
			if formula != "" {
				return nil, fmt.Errorf("%w: %s cannot contain a formula", errRangeListCellUnsupported, cell)
			}
			switch kind {
			case excelize.CellTypeSharedString, excelize.CellTypeInlineString, excelize.CellTypeNumber, excelize.CellTypeUnset:
			case excelize.CellTypeBool:
				if value == "1" {
					value = "true"
				} else {
					value = "false"
				}
			default:
				return nil, fmt.Errorf("%w: %s must contain a stored text, number or boolean value", errRangeListCellUnsupported, cell)
			}
		}
		if value != "" {
			if len(value) > 256 || strings.TrimSpace(value) != value || strings.IndexFunc(value, unicode.IsControl) >= 0 {
				return nil, fmt.Errorf("%w: %s needs trimmed text up to 256 bytes", errRangeListCellUnsupported, cell)
			}
			values = append(values, value)
		}
	}
	return values, nil
}

func (r ValidationRule) accepts(change CellChange) bool {
	// The server never executes a formula to establish a validation result.
	if change.Formula != "" {
		return false
	}
	if change.Value == nil || change.Value == "" {
		return r.AllowBlank
	}
	if r.Type == "list" {
		input := fmt.Sprint(change.Value)
		for _, option := range r.Options {
			if strings.EqualFold(input, option) {
				return true
			}
		}
		return false
	}
	number, valid := validationNumberInput(change.Value)
	if !valid || r.Type == "whole" && math.Trunc(number) != number {
		return false
	}
	first := *r.Minimum
	switch r.Operator {
	case "between":
		return number >= first && number <= *r.Maximum
	case "notBetween":
		return number < first || number > *r.Maximum
	case "equal":
		return number == first
	case "notEqual":
		return number != first
	case "greaterThan":
		return number > first
	case "greaterThanOrEqual":
		return number >= first
	case "lessThan":
		return number < first
	case "lessThanOrEqual":
		return number <= first
	}
	return false
}
