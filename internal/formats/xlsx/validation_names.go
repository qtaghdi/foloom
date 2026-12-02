package xlsx

import (
	"encoding/xml"
	"fmt"
	"regexp"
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

func namedValidationSources(file *excelize.File) map[string]namedValidationSource {
	var workbook struct {
		XMLName xml.Name `xml:"http://schemas.openxmlformats.org/spreadsheetml/2006/main workbook"`
		Names   []struct {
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
	for _, name := range file.GetSheetList() {
		key := strings.ToLower(name)
		if _, repeated := sheets[key]; repeated {
			sheets[key] = ""
		} else {
			sheets[key] = name
		}
	}
	names := make(map[string]namedValidationSource)
	seen := make(map[string]bool)
	for _, name := range workbook.Names {
		if !validValidationSourceName(name.Name) {
			continue
		}
		key := strings.ToLower(name.Name)
		if seen[key] {
			delete(names, key)
			continue
		}
		seen[key] = true
		if name.Local != nil || name.Function || name.Procedure {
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
	expression = strings.TrimPrefix(expression, "=")
	boundary := strings.LastIndexByte(expression, '!')
	if boundary < 1 || strings.ContainsAny(expression, "[]") {
		return validationSource{}, false
	}
	sheet, ref := expression[:boundary], expression[boundary+1:]
	if strings.HasPrefix(sheet, "'") && strings.HasSuffix(sheet, "'") && len(sheet) >= 3 {
		sheet = sheet[1 : len(sheet)-1]
		if strings.Contains(strings.ReplaceAll(sheet, "''", ""), "'") {
			return validationSource{}, false
		}
		sheet = strings.ReplaceAll(sheet, "''", "'")
	} else if !unquotedValidationSheet.MatchString(sheet) {
		return validationSource{}, false
	}
	rect, err := validationRef(ref)
	if err != nil || !strings.EqualFold(absoluteRuleRange(rect), ref) || rect.c1 != rect.c2 || rect.r2-rect.r1 >= 100 {
		return validationSource{}, false
	}
	return validationSource{sheet, absoluteRuleRange(rect), rect}, true
}

func resolveRuleSource(sheet string, rule ValidationRule, names map[string]namedValidationSource) (validationSource, error) {
	if rule.SourceName != "" {
		source, found := names[strings.ToLower(rule.SourceName)]
		if !found {
			return validationSource{}, fmt.Errorf("dropdown name must refer to one workbook-scoped absolute local column of up to 100 cells")
		}
		return source.source, nil
	}
	rect, _ := validationRef(rule.SourceRange)
	return validationSource{sheet, absoluteRuleRange(rect), rect}, nil
}
