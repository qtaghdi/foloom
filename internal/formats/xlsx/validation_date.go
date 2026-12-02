package xlsx

import "strings"

func (s *Session) uses1904DateSystem() bool {
	properties, err := s.file.GetWorkbookProps()
	return err == nil && properties.Date1904 != nil && *properties.Date1904
}

// A literal date rule compares stored serials in the workbook's date system.
// Dates with a time of day use fractional serials. This read-only policy leaves
// the native date definition intact and never evaluates a formula operand.
func nativeLiteralDateValidation(operator, first, second string, allowBlank bool) *ValidationRule {
	first, second = strings.TrimPrefix(strings.TrimSpace(first), "="), strings.TrimPrefix(strings.TrimSpace(second), "=")
	if strings.ContainsAny(first+second, "xXpP_") {
		return nil
	}
	rule := parseSupportedValidation("decimal", operator, first, second, allowBlank)
	if rule == nil || rule.hasReferencedBounds() {
		return nil
	}
	return rule
}
