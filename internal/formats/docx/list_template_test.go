package docx

import (
	"context"
	"strings"
	"testing"
)

func TestPortableListTemplateRequiresEquivalentNativeNumbering(t *testing.T) {
	session, _ := createTest(t)
	initial := mustSnapshot(t, session)
	preview, err := session.Apply(context.Background(), ApplyInput{
		SessionID: initial.ID, BaseRevision: initial.Revision,
		Operations: []Operation{{Type: "define_list", ListDefinition: &ListDefinition{Key: "numbered", Kind: "decimal", Start: 10, Compound: true}},
			{Type: "define_list", ListDefinition: &ListDefinition{Key: "bullet", Kind: "bullet"}}},
	}, "human")
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Lists) != 2 || preview.Lists[0].Template == nil || *preview.Lists[0].Template != (ListTemplate{Kind: "decimal", Start: 10, Compound: true}) ||
		preview.Lists[1].Template == nil || *preview.Lists[1].Template != (ListTemplate{Kind: "bullet", Start: 1}) {
		t.Fatalf("missing canonical templates: %+v", preview.Lists)
	}
	raw := string(session.pkg.partData(session.pkg.numberingPath, nil))
	writer := strings.NewReplacer(`<w:multiLevelType w:val="multilevel"/>`, "", `<w:lvlJc w:val="left"/>`, `<w:lvlJc w:val="start"/>`,
		`w:left=`, `w:start=`, `</w:lvl>`, `<w:rPr/></w:lvl>`).Replace(raw)
	for _, tc := range []struct {
		name, xml string
		eligible  bool
	}{
		{"Writer normalization", writer, true},
		{"different start position", strings.Replace(writer, `w:pos="720"`, `w:pos="900"`, 1), false},
		{"explicit restart", strings.Replace(writer, `<w:numFmt w:val="decimal"/>`, `<w:numFmt w:val="decimal"/><w:lvlRestart w:val="0"/>`, 1), false},
		{"custom glyph font", strings.Replace(writer, `<w:rPr/>`, `<w:rPr><w:rFonts w:ascii="Symbol"/></w:rPr>`, 1), false},
		{"paragraph style link", strings.Replace(writer, `<w:numFmt w:val="decimal"/>`, `<w:numFmt w:val="decimal"/><w:pStyle w:val="Heading1"/>`, 1), false},
		{"missing start", strings.Replace(writer, `<w:start w:val="10"/>`, "", 1), false},
		{"overridden instance", strings.Replace(writer, `</w:num>`, `<w:lvlOverride w:ilvl="0"><w:startOverride w:val="27"/></w:lvlOverride></w:num>`, 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, err := parseXML([]byte(tc.xml))
			if err != nil {
				t.Fatal(err)
			}
			catalog := readNumbering(root)
			if eligible := catalog.templates[preview.Lists[0].ID] != nil; eligible != tc.eligible {
				t.Fatalf("template eligibility = %v, want %v", eligible, tc.eligible)
			}
			if catalog.templates[preview.Lists[1].ID] == nil {
				t.Fatal("unrelated bullet template lost")
			}
		})
	}
}
