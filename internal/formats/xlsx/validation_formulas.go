package xlsx

import (
	"encoding/xml"
	"strings"

	"github.com/xuri/excelize/v2"
)

type nativeValidationFormula struct {
	XMLName  xml.Name
	Range    string `xml:"sqref,attr"`
	Type     string `xml:"type,attr"`
	Operator string `xml:"operator,attr"`
	First    string `xml:"formula1"`
}

func (s *Session) readNativeValidationFormulas(sheet string) []nativeValidationFormula {
	var workbook workbookPackage
	var relationships packageRelationships
	if !s.loadConditionalPackageXML("xl/workbook.xml", &workbook) ||
		!s.loadConditionalPackageXML("xl/_rels/workbook.xml.rels", &relationships) {
		return nil
	}
	sheetPath, _ := conditionalPartPaths(workbook, relationships, sheet)
	var worksheet struct {
		Rules []nativeValidationFormula `xml:"dataValidations>dataValidation"`
	}
	if !s.loadConditionalPackageXML(sheetPath, &worksheet) {
		return nil
	}
	return worksheet.Rules
}

func escapedValidationList(formula string) bool {
	for _, delimiter := range []string{"&quot;", "&#34;", "&#x22;"} {
		if strings.HasPrefix(formula, delimiter) && strings.HasSuffix(formula, delimiter) {
			return true
		}
	}
	return false
}

// Excelize has already decoded ampersands, so applying a second generic
// unescape to a quoted list can turn a literal "&copy;" option into "©".
// Decode Calc's standard list formula from its XML once for both reading and
// enforcement. Excelize returns standard rules first, then extended rules.
func (s *Session) readableDataValidations(sheet string) ([]*excelize.DataValidation, error) {
	rules, err := s.file.GetDataValidations(sheet)
	if err != nil {
		return nil, err
	}
	var native []nativeValidationFormula
	var loaded bool
	for index, rule := range rules {
		if rule.Type == "list" && escapedValidationList(rule.Formula1) {
			if !loaded {
				native = s.readNativeValidationFormulas(sheet)
				loaded = true
			}
			if index < len(native) {
				match := native[index]
				if (match.XMLName.Space == spreadsheetNamespace || match.XMLName.Space == strictSpreadsheetNamespace) &&
					match.Range == rule.Sqref && match.Type == rule.Type && match.Operator == rule.Operator &&
					strings.HasPrefix(match.First, `"`) && strings.HasSuffix(match.First, `"`) {
					rule.Formula1 = match.First
				}
			}
		} else {
			rule.Formula1 = decodeValidationFormula(rule.Formula1)
		}
		rule.Formula2 = decodeValidationFormula(rule.Formula2)
	}
	return rules, nil
}
