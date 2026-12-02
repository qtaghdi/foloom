package xlsx

import (
	"encoding/xml"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

var validationSourceName = regexp.MustCompile(`(?i)^[A-Z_][A-Z0-9_.]{0,254}$`)
var unquotedValidationSheet = regexp.MustCompile(`(?i)^[A-Z_][A-Z0-9_.]*$`)

func validValidationSourceName(name string) bool {
	return validationSourceName.MatchString(name) && !simpleRuleRange.MatchString(name) && !strings.HasPrefix(strings.ToLower(name), "_xlnm.")
}

type validationSource struct {
	sheet string
	ref   string
	rect  validationRect
}

type namedValidationSource struct {
	name   string
	source validationSource
}

type validationNameKey struct {
	scope string
	name  string
}

const invalidValidationNameScope = "\x00"

type validationNames map[validationNameKey]namedValidationSource

func namedValidationSources(file *excelize.File) validationNames {
	var workbook struct {
		XMLName xml.Name `xml:"http://schemas.openxmlformats.org/spreadsheetml/2006/main workbook"`
		Sheets  []struct {
			Name string `xml:"name,attr"`
		} `xml:"sheets>sheet"`
		Names []struct {
			Name      string  `xml:"name,attr"`
			Local     *string `xml:"localSheetId,attr"`
			Function  bool    `xml:"function,attr"`
			Procedure bool    `xml:"vbProcedure,attr"`
			Target    string  `xml:",chardata"`
		} `xml:"definedNames>definedName"`
	}
	raw, _ := file.Pkg.Load("xl/workbook.xml")
	data, _ := raw.([]byte)
	if xml.Unmarshal(data, &workbook) != nil || len(workbook.Names) == 0 {
		return nil
	}
	sheets := make(map[string]string)
	for _, sheet := range workbook.Sheets {
		key := strings.ToLower(sheet.Name)
		if _, repeated := sheets[key]; repeated {
			sheets[key] = ""
		} else {
			sheets[key] = sheet.Name
		}
	}
	names := make(validationNames)
	for _, name := range workbook.Names {
		if !validValidationSourceName(name.Name) {
			continue
		}
		key := validationNameKey{name: strings.ToLower(name.Name)}
		if name.Local != nil {
			index, err := strconv.Atoi(*name.Local)
			if err != nil || index < 0 || index >= len(workbook.Sheets) {
				names[validationNameKey{scope: invalidValidationNameScope, name: key.name}] = namedValidationSource{}
				continue
			}
			key.scope = strings.ToLower(workbook.Sheets[index].Name)
			if sheets[key.scope] == "" {
				names[validationNameKey{scope: invalidValidationNameScope, name: key.name}] = namedValidationSource{}
				continue
			}
		}
		// Even an unsupported definition takes precedence in its own scope.
		// Do not fall through to a different dropdown source.
		if _, repeated := names[key]; repeated {
			names[key] = namedValidationSource{}
			continue
		}
		names[key] = namedValidationSource{}
		if name.Function || name.Procedure {
			continue
		}
		source, ok := fixedNamedValidationSource(name.Target)
		source.sheet = sheets[strings.ToLower(source.sheet)]
		if ok && source.sheet != "" {
			names[key] = namedValidationSource{name.Name, source}
		}
	}
	return names
}

func fixedNamedValidationSource(expression string) (validationSource, bool) {
	sheet, ref, qualified := splitValidationSheetReference(expression)
	if !qualified {
		return validationSource{}, false
	}
	rect, err := validationRef(ref)
	if err != nil || !strings.EqualFold(absoluteRuleRange(rect), ref) || rect.dropdownSourceLength() == 0 {
		return validationSource{}, false
	}
	return validationSource{sheet, absoluteRuleRange(rect), rect}, true
}

func splitValidationSheetReference(expression string) (string, string, bool) {
	expression = strings.TrimPrefix(expression, "=")
	boundary := strings.LastIndexByte(expression, '!')
	if boundary < 1 || strings.ContainsAny(expression, "[]") {
		return "", "", false
	}
	sheet, ref := expression[:boundary], expression[boundary+1:]
	if strings.HasPrefix(sheet, "'") && strings.HasSuffix(sheet, "'") && len(sheet) >= 3 {
		sheet = sheet[1 : len(sheet)-1]
		if strings.Contains(strings.ReplaceAll(sheet, "''", ""), "'") {
			return "", "", false
		}
		sheet = strings.ReplaceAll(sheet, "''", "'")
	} else if !unquotedValidationSheet.MatchString(sheet) {
		return "", "", false
	}
	return sheet, ref, true
}

func (names validationNames) lookup(sheet string, rule ValidationRule) (namedValidationSource, bool) {
	name := strings.ToLower(rule.SourceName)
	if _, invalid := names[validationNameKey{scope: invalidValidationNameScope, name: name}]; invalid ||
		rule.sourceNameScope != "" && !strings.EqualFold(rule.sourceNameScope, sheet) {
		return namedValidationSource{}, false
	}
	if local, exists := names[validationNameKey{scope: strings.ToLower(sheet), name: name}]; exists {
		return local, local.name != ""
	}
	if rule.sourceNameScope != "" {
		return namedValidationSource{}, false
	}
	workbook := names[validationNameKey{name: name}]
	return workbook, workbook.name != ""
}

func resolveRuleSource(sheet string, rule ValidationRule, names validationNames) (validationSource, error) {
	if rule.SourceName != "" {
		source, found := names.lookup(sheet, rule)
		if !found {
			return validationSource{}, fmt.Errorf("dropdown name must resolve on the rule worksheet to one absolute local row or column of up to 100 cells")
		}
		return source.source, nil
	}
	rect, _ := validationRef(rule.SourceRange)
	return validationSource{sheet, absoluteRuleRange(rect), rect}, nil
}
