package xlsx

import "strings"

func (s *Session) uses1904DateSystem() bool {
	properties, err := s.file.GetWorkbookProps()
	return err == nil && properties.Date1904 != nil && *properties.Date1904
}

// Compare date serials in the workbook's date system, including time fractions.
// A bound can be a literal or a same-sheet absolute reference to a saved number.
// The native date definition remains intact and no formula is evaluated.
func nativeDateValidation(operator, first, second string, allowBlank bool) *ValidationRule {
	first, second = strings.TrimPrefix(strings.TrimSpace(first), "="), strings.TrimPrefix(strings.TrimSpace(second), "=")
	for _, bound := range []string{first, second} {
		if strings.ContainsAny(bound, "xXpP_") && canonicalConditionalCell(bound) == "" {
			return nil
		}
	}
	return parseSupportedValidation("decimal", operator, first, second, allowBlank)
}
