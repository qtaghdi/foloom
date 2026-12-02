package xlsx

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNativeTableFilterSetsClearsAndRestoresVisibility(t *testing.T) {
	content, err := os.ReadFile("../../../testdata/xlsx/compatibility/feature-rich.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "table-filter.xlsx")
	if err := os.WriteFile(file, content, 0600); err != nil {
		t.Fatal(err)
	}
	session, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	sheet := "Compatibility"
	start := session.Snapshot().Revision
	tab, err := session.Apply(start, "human", []Operation{{Type: "create_table", Sheet: sheet, Range: "A1:C4", TableName: "Categories"}})
	if err != nil {
		t.Fatal(err)
	}
	unfiltered, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	filter := Operation{Type: "set_table_filter", Sheet: sheet, TableName: "Categories", TableFilter: &TableFilter{Column: 1, Values: []string{"Alpha", "Gamma"}}}
	saved, err := session.Apply(tab.Revision, "ai", []Operation{filter})
	if err != nil {
		t.Fatal(err)
	}
	read := func(hidden []int, values []string) {
		t.Helper()
		result, err := session.ReadRange(sheet, "A1:C4")
		if err != nil || len(result.Tables) != 1 || !result.Tables[0].Filterable || !reflect.DeepEqual(result.HiddenRows, hidden) {
			t.Fatalf("filter visibility: %+v, tables=%+v %v", result.HiddenRows, result.Tables, err)
		}
		if values == nil && result.Tables[0].Filter != nil || values != nil && (result.Tables[0].Filter == nil || !reflect.DeepEqual(result.Tables[0].Filter.Values, values)) {
			t.Fatalf("filter values: %+v", result.Tables[0].Filter)
		}
	}
	read([]int{3}, []string{"Alpha", "Gamma"})
	native, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	assertOtherPartsEqual(t, unfiltered, native, "xl/worksheets/sheet1.xml", "xl/tables/table1.xml")
	different := filter
	different.TableFilter = &TableFilter{Column: 2, Values: []string{"845.25"}}
	if _, err := session.Apply(saved.Revision, "ai", []Operation{different}); err == nil {
		t.Fatal("numeric value filter was accepted")
	}
	afterReject, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(native, afterReject) || session.Snapshot().Revision != saved.Revision {
		t.Fatalf("rejected table filter modified saved workbook: %v", err)
	}
	cleared, err := session.Apply(saved.Revision, "human", []Operation{{Type: "clear_table_filter", Sheet: sheet, TableName: "Categories"}})
	if err != nil {
		t.Fatal(err)
	}
	read(nil, nil)
	noop, err := session.Apply(cleared.Revision, "human", []Operation{{Type: "clear_table_filter", Sheet: sheet, TableName: "Categories"}})
	if err != nil || noop.Revision != cleared.Revision {
		t.Fatalf("clearing an already empty filter advanced history: %+v %v", noop, err)
	}
	if _, err := session.RestoreHistory(cleared.Revision, "human", "undo"); err != nil {
		t.Fatal(err)
	}
	read([]int{3}, []string{"Alpha", "Gamma"})
}

func TestNativeTableFilterPreservesUnsupportedCriteriaAndHiddenRows(t *testing.T) {
	part := []byte(`<table xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" ref="A1:B4"><autoFilter ref="A1:B4"><filterColumn colId="1"><top10 val="10"/></filterColumn></autoFilter></table>`)
	parsed, err := readTablePart(part)
	if err != nil || !parsed.locked {
		t.Fatalf("unsupported criteria were editable: %+v %v", parsed, err)
	}
	sheet := []byte(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="3" hidden="1"/></sheetData></worksheet>`)
	rect, _ := validationRef("A1:B4")
	if _, err := patchFilterRows(sheet, rect, nil, map[int]bool{3: true}); err == nil {
		t.Fatal("an independently hidden row was treated as filter-owned")
	}
}
