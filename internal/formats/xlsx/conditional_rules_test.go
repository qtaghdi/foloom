package xlsx

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestConditionalRuleTransactions(t *testing.T) {
	file := filepath.Join(t.TempDir(), "rules.xlsx")
	original, err := os.ReadFile("../../../testdata/xlsx/compatibility/feature-rich.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, original, 0600); err != nil {
		t.Fatal(err)
	}
	session, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	sheet := "Compatibility"
	minimum, maximum := 12.5, 21.0
	priority := 8
	op := Operation{Type: "set_conditional_format", Sheet: sheet, Range: "C2:C4", Conditional: &ConditionalRule{
		Operator: "between", Minimum: &minimum, Maximum: &maximum, Fill: "#D0E0F0", Priority: &priority,
	}}
	start := session.Snapshot().Revision
	updated, err := session.Apply(start, "human", []Operation{op})
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	assertOtherPartsEqual(t, original, after, "xl/worksheets/sheet1.xml", "xl/styles.xml")
	beforeParts, err := worksheetParts(original)
	if err != nil {
		t.Fatal(err)
	}
	afterParts, err := worksheetParts(after)
	if err != nil {
		t.Fatal(err)
	}
	beforeWorksheet, err := parseConditionalSheet(beforeParts["xl/worksheets/sheet1.xml"])
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range beforeWorksheet.groups {
		for _, rule := range group.rules {
			if !bytes.Contains(afterParts["xl/worksheets/sheet1.xml"], beforeParts["xl/worksheets/sheet1.xml"][rule.start:rule.end]) {
				t.Fatalf("preexisting rule changed: priority %d", rule.priority)
			}
		}
	}

	result, err := session.ReadRange(sheet, "C2:C4")
	if err != nil || len(result.ConditionalRules) != 2 || len(result.ConditionalFormatting) != 2 {
		t.Fatalf("read saved rule: %+v %v", result, err)
	}
	authored := result.ConditionalRules[1]
	if authored.ExistingPriority != 8 || authored.Fill != "#D0E0F0" || *authored.Maximum != maximum {
		t.Fatalf("saved rule = %+v", authored)
	}
	if result.ConditionalFormatting[0].Priority != 1 || result.ConditionalFormatting[1].Priority != 8 {
		t.Fatalf("preview priorities = %+v", result.ConditionalFormatting)
	}
	if style := result.ConditionalFormatting[1].Style; style == nil || style.FillColor != "#D0E0F0" {
		t.Fatalf("rendered fill = %+v", style)
	}

	occupied := 2
	op.RulePriority, op.Conditional.Priority = &priority, &occupied
	if _, err := session.Apply(updated.Revision, "ai", []Operation{op}); !errors.Is(err, ErrConditionalFormatting) {
		t.Fatalf("duplicate priority: %v", err)
	}
	invalid := Operation{Type: "delete_conditional_format", Sheet: sheet, Range: "I2:I4", RulePriority: &occupied}
	if _, err := session.Apply(updated.Revision, "ai", []Operation{invalid}); !errors.Is(err, ErrConditionalFormatting) {
		t.Fatalf("unsupported text-rule deletion: %v", err)
	}
	current, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(after, current) || session.Snapshot().Revision != updated.Revision {
		t.Fatalf("rejection changed the workbook: %v", err)
	}

	newPriority := 7
	op.Conditional = &ConditionalRule{Operator: "greaterThan", Minimum: &minimum, Fill: "#C6EFCE", Priority: &newPriority}
	reordered, err := session.Apply(updated.Revision, "ai", []Operation{op})
	if err != nil {
		t.Fatal(err)
	}
	removed, err := session.Apply(reordered.Revision, "human", []Operation{{Type: "delete_conditional_format", Sheet: sheet, Range: "C2:C4", RulePriority: &newPriority}})
	if err != nil {
		t.Fatal(err)
	}
	result, err = session.ReadRange(sheet, "C2:C4")
	if err != nil || len(result.ConditionalRules) != 1 || result.ConditionalRules[0].ExistingPriority != 1 {
		t.Fatalf("deleting a sibling changed the original: %+v %v", result.ConditionalRules, err)
	}
	if _, err := session.RestoreHistory(removed.Revision, "human", "undo"); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	result, err = reopened.ReadRange(sheet, "C2:C4")
	if err != nil || len(result.ConditionalRules) != 2 || result.ConditionalRules[1].ExistingPriority != 7 ||
		result.ConditionalRules[1].Operator != "greaterThan" || result.ConditionalRules[1].Fill != "#C6EFCE" {
		t.Fatalf("reopen restored rule: %+v %v", result.ConditionalRules, err)
	}
}
