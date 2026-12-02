package xlsx

import (
	"bytes"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestFixedNamedValidationSource(t *testing.T) {
	source, valid := fixedNamedValidationSource("='Team''s options'!$A$1:$A$3")
	if !valid || source.sheet != "Team's options" || source.ref != "$A$1:$A$3" {
		t.Fatalf("quoted local range did not resolve: %+v", source)
	}
	row, valid := fixedNamedValidationSource("Sheet1!$A$1:$CV$1")
	if !valid || row.rect.dropdownSourceLength() != 100 {
		t.Fatalf("supported horizontal name did not resolve: %+v", row)
	}
	for _, reference := range []string{
		"'[Other.xlsx]Team''s options'!$A$1:$A$3",
		"Sheet1:Sheet3!$A$1:$A$3",
		"Sheet1!$A$1:$B$3",
		"Sheet1!$A$1:$A$101",
		"Sheet1!$A$1:$CW$1",
		"Sheet1!$A$1:A3",
		"Sheet1!A3",
		"OFFSET(Sheet1!$A$1,0,0,3,1)",
		"Sheet1!$A$1:$A$3,Sheet1!$B$1:$B$3",
		"'Bad'quote'!$A$1:$A$3",
	} {
		if _, valid := fixedNamedValidationSource(reference); valid {
			t.Errorf("unsupported named reference accepted: %s", reference)
		}
	}
}

func TestNamedValidationSourcesIgnoreLocalAndShadowedNames(t *testing.T) {
	workbook := excelize.NewFile()
	defer func() { _ = workbook.Close() }()
	for _, name := range []excelize.DefinedName{
		{Name: "AvailableTeams", RefersTo: "Sheet1!$A$1:$A$5"},
		{Name: "ShadowedTeams", RefersTo: "Sheet1!$A$1:$A$5"},
		{Name: "shadowedteams", RefersTo: "Sheet1!$B$1:$B$5", Scope: "Sheet1"},
		{Name: "LocalTeams", RefersTo: "Sheet1!$A$1:$A$5", Scope: "Sheet1"},
	} {
		if err := workbook.SetDefinedName(&name); err != nil {
			t.Fatal(err)
		}
	}
	buffer, err := workbook.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := excelize.OpenReader(bytes.NewReader(buffer.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	names := namedValidationSources(reopened)
	if len(names) != 1 || names["availableteams"].name != "AvailableTeams" {
		t.Fatalf("unexpected available named sources: %+v", names)
	}
}
