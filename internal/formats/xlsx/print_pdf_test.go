package xlsx

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestPrintPlanShowsExplicitSettings(t *testing.T) {
	content := samplePrintWorkbook(t, "SUM(B2:B3)")
	plan, err := InspectPrintPlan(content)
	if err != nil || len(plan.Sheets) != 2 || plan.Sheets[1].Name != "Unprinted" || plan.Sheets[1].Area != "" {
		t.Fatalf("plan: %+v %v", plan, err)
	}
	sheet := plan.Sheets[0]
	if sheet.Name != "Sheet1" || sheet.Area != "Sheet1!$A$1:$B$42" || sheet.Titles != "Sheet1!$1:$1" ||
		sheet.Orientation != "landscape" || sheet.Scale == nil || *sheet.Scale != 90 || !plan.HasFormulas {
		t.Fatalf("wrong print settings: %+v %+v", sheet, plan)
	}
}

func TestPrintPlanRequiresManualReviewForUnsupportedFormula(t *testing.T) {
	content := samplePrintWorkbook(t, "INDIRECT(A1)")
	_, err := InspectPrintPlan(content)
	if !errors.Is(err, ErrPrintUnsupported) {
		t.Fatalf("unexpected classification: %v", err)
	}
}

func TestPrintPDFWithLibreOffice(t *testing.T) {
	if os.Getenv("FOLOOM_TEST_LIBREOFFICE") != "1" {
		t.Skip("set FOLOOM_TEST_LIBREOFFICE=1 to run Calc")
	}
	content := samplePrintWorkbook(t, "SUM(B2:B3)")
	dir := t.TempDir()
	source, destination := filepath.Join(dir, "source.xlsx"), filepath.Join(dir, "print.pdf")
	if err := os.WriteFile(source, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ExportPrintPDF(context.Background(), source, destination); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(destination)
	if err != nil || !bytes.HasPrefix(before, []byte("%PDF-")) {
		t.Fatalf("exported PDF: %v (%d bytes)", err, len(before))
	}
	if err := ExportPrintPDF(context.Background(), source, destination); err == nil {
		t.Fatal("existing PDF was accepted as a new target")
	}
	sourceAfter, err := os.ReadFile(source)
	if err != nil || !bytes.Equal(content, sourceAfter) {
		t.Fatal("source workbook changed")
	}
	pdfAfter, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(before, pdfAfter) {
		t.Fatal("separate output changed")
	}
}

func samplePrintWorkbook(t *testing.T, formula string) []byte {
	t.Helper()
	file := excelize.NewFile()
	defer file.Close()
	const sheet = "Sheet1"
	landscape, scale, paper := "landscape", uint(90), 9
	for _, err := range []error{
		file.SetPageLayout(sheet, &excelize.PageLayoutOptions{Orientation: &landscape, AdjustTo: &scale, Size: &paper}),
		file.SetDefinedName(&excelize.DefinedName{Name: "_xlnm.Print_Area", RefersTo: "Sheet1!$A$1:$B$42", Scope: sheet}),
		file.SetDefinedName(&excelize.DefinedName{Name: "_xlnm.Print_Titles", RefersTo: "Sheet1!$1:$1", Scope: sheet}),
		file.SetCellValue(sheet, "A1", "Print sample"),
		file.SetCellInt(sheet, "B2", 21),
		file.SetCellInt(sheet, "B3", 23),
		file.SetCellFormula(sheet, "B4", formula),
		file.SetCellValue(sheet, "A42", "Last row"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := file.NewSheet("Unprinted"); err != nil {
		t.Fatal(err)
	}
	content, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return content.Bytes()
}
