package xlsx

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNativeChartAuthoringPreservesOtherDrawingAndHistory(t *testing.T) {
	source, err := os.ReadFile(compatibilityFixturePath(t, "feature-rich.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "Chart data.xlsx")
	if err := os.WriteFile(file, source, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	title := "A < B"
	op := Operation{Type: "add_chart", Sheet: "Compatibility", Cell: "P20", Title: &title, Chart: &ChartInput{
		Kind: "line", Series: []ChartSource{{NameCell: "C1", CategoryRange: "A2:A4", ValueRange: "C2:C4"}},
	}}
	initial := s.Snapshot()
	saved, err := s.Apply(initial.Revision, "human", []Operation{op})
	if err != nil {
		t.Fatal(err)
	}
	objects, err := s.ReadSheetObjects("Compatibility")
	if err != nil || len(objects.Charts) != 2 || len(objects.Images) != 1 {
		t.Fatalf("objects %+v, %v", objects, err)
	}
	newChart := objects.Charts[1]
	if newChart.Title != title || newChart.Row != 19 || newChart.Column != 15 || !reflect.DeepEqual(newChart.Series[0].Values, []float64{10, 20, 30}) {
		t.Fatalf("created chart %+v", newChart)
	}
	first, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	chartPath := "xl/charts/foloomchart1.xml"
	assertOtherPartsEqual(t, source, first, "[Content_Types].xml", "xl/drawings/drawing1.xml", "xl/drawings/_rels/drawing1.xml.rels", chartPath)
	index := 1
	edit := Operation{Type: "set_chart_series", Sheet: "Compatibility", Cell: "P20", ObjectID: newChart.ID,
		ChartSeriesIndex: &index, Chart: &ChartInput{Series: []ChartSource{{CategoryRange: "A2:A4", ValueRange: "B2:B4"}}}}
	changed, err := s.Apply(saved.Revision, "ai", []Operation{edit})
	if err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	assertOtherPartsEqual(t, first, second, chartPath)
	parts, _, _, err := conditionalPackageParts(second, "Compatibility")
	if err != nil {
		t.Fatal(err)
	}
	native, err := readWorksheetForValidation(parts[chartPath])
	if err != nil || !bytes.Contains(native, []byte(`<c:pt idx="2"><c:v>420.75</c:v></c:pt>`)) {
		t.Fatalf("native chart cache missing: %v", err)
	}
	reopened, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.ReadSheetObjects("Compatibility")
	reopened.Close()
	if err != nil || !reflect.DeepEqual(got.Charts[1].Series[0].Values, []float64{1250.5, 845.25, 420.75}) {
		t.Fatalf("reopened chart %+v %v", got, err)
	}
	edit.Chart.Series[0].ValueRange = "B1:B3"
	if _, err := s.Apply(changed.Revision, "ai", []Operation{edit}); err == nil {
		t.Fatal("accepted text as numeric chart source")
	}
	current, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(current, second) || s.Snapshot().Revision != changed.Revision {
		t.Fatal("rejected series update mutated the workbook")
	}
	if _, err := s.RestoreHistory(changed.Revision, "human", "undo"); err != nil {
		t.Fatal(err)
	}
	current, err = os.ReadFile(file)
	if err != nil || !bytes.Equal(current, first) {
		t.Fatal("undo did not restore the preceding bytes")
	}
}
