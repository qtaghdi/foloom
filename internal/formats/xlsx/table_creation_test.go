package xlsx

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCreateNativeTablePreservesWorkbookAndUndo(t *testing.T) {
	content, err := os.ReadFile("../../../testdata/xlsx/compatibility/feature-rich.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	sheets, err := worksheetParts(content)
	if err != nil {
		t.Fatal(err)
	}
	sheetPart := "xl/worksheets/sheet1.xml"
	priorFilter := []byte(`<autoFilter ref="N1:P4"><sortState ref="N2:P4"><sortCondition ref="N2:N4" descending="1"/></sortState></autoFilter>`)
	sheet := bytes.Replace(sheets[sheetPart], []byte("<mergeCells"), append(priorFilter, []byte("<mergeCells")...), 1)
	content, err = replaceZIPParts(content, map[string][]byte{sheetPart: sheet})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "table.xlsx")
	if err := os.WriteFile(file, content, 0600); err != nil {
		t.Fatal(err)
	}
	session, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	revision := session.Snapshot().Revision
	op := Operation{Type: "create_table", Sheet: "Compatibility", Range: "A1:C4", TableName: "ScoresTable"}
	saved, err := session.Apply(revision, "human", []Operation{op})
	if err != nil || saved.Revision != revision+1 {
		t.Fatalf("save table: %+v %v", saved, err)
	}
	newBytes, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	assertOtherPartsEqual(t, content, newBytes, "[Content_Types].xml", sheetPart, "xl/tables/table1.xml", "xl/worksheets/_rels/sheet1.xml.rels")
	parts, _, _, err := conditionalPackageParts(newBytes, "Compatibility")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := readWorksheetForValidation(parts["xl/tables/table1.xml"])
	if err != nil || !bytes.Contains(raw, []byte(`<autoFilter ref="A1:C4"/>`)) || !bytes.Contains(raw, []byte(`<tableColumn id="3" name="Score"/>`)) {
		t.Fatalf("native table: %s %v", raw, err)
	}
	worksheet, err := readWorksheetForValidation(parts[sheetPart])
	if err != nil || !bytes.Contains(worksheet, priorFilter) {
		t.Fatalf("preceding autofilter and sort state changed: %v", err)
	}
	result, err := session.ReadRange("Compatibility", "A1:C4")
	if err != nil || len(result.Tables) != 1 || result.Tables[0].Name != "ScoresTable" || result.Rows[0][0].Value != "Category" {
		t.Fatalf("table read: %+v %v", result, err)
	}
	op.TableName = "OtherScoreTable"
	if _, err := session.Apply(saved.Revision, "ai", []Operation{op}); err == nil {
		t.Fatal("overlapping table was accepted")
	}
	op.Range = "A1:C7"
	if _, err := session.Apply(saved.Revision, "ai", []Operation{op}); err == nil {
		t.Fatal("merged cell table was accepted")
	}
	out, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(newBytes, out) || session.Snapshot().Revision != saved.Revision {
		t.Fatalf("rejected table operation changed the workbook: %v", err)
	}
	restored, err := session.RestoreHistory(saved.Revision, "human", "undo")
	if err != nil {
		t.Fatal(err)
	}
	out, err = os.ReadFile(file)
	if err != nil || !bytes.Equal(content, out) {
		t.Fatalf("undo failed to restore exact workbook bytes: %v", err)
	}
	if _, err := session.RestoreHistory(restored.Revision, "human", "redo"); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	result, err = reopened.ReadRange("Compatibility", "A1:C4")
	if err != nil || len(result.Tables) != 1 || result.Tables[0].Name != "ScoresTable" {
		t.Fatalf("reopened table: %+v %v", result.Tables, err)
	}
}

func TestCreateNativeTableRejectsWorksheetFilterAndArrayOverlap(t *testing.T) {
	const start = `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`
	for name, source := range map[string]string{
		"sheet filter": start + `<sheetData/><autoFilter ref="A1:B4"/></worksheet>`,
		"array":        start + `<sheetData><row><c r="A1"><f t="array" ref="A1:B4">TRANSPOSE(C1:F2)</f></c></row></sheetData></worksheet>`,
	} {
		t.Run(name, func(t *testing.T) {
			target, _ := validationRef("A2:C3")
			if _, err := insertTableInWorksheet([]byte(source), target, "rId1"); err == nil {
				t.Fatal("overlap accepted")
			}
		})
	}
}
