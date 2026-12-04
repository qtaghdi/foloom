package officeqa

import (
	"bytes"
	"errors"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/xlsx"
	"github.com/xuri/excelize/v2"
)

func TestCalcResavesDateStopRulesInBothDateSystems(t *testing.T) {
	executable := requireLibreOffice(t)
	for _, calendar := range []struct {
		name     string
		date1904 bool
		january  int
	}{{"1900", false, 45292}, {"1904", true, 43830}} {
		t.Run(calendar.name, func(t *testing.T) {
			const sheet = "Sheet1"
			const filter = "xlsx:Calc MS Excel 2007 XML"
			dateFormat := "yyyy-mm-dd"
			original := filepath.Join(t.TempDir(), "Calendar validation.xlsx")
			file := excelize.NewFile()
			style, err := file.NewStyle(&excelize.Style{CustomNumFmt: &dateFormat})
			if err != nil {
				t.Fatal(err)
			}
			for _, err := range []error{
				file.SetWorkbookProps(&excelize.WorkbookPropsOptions{Date1904: &calendar.date1904}),
				file.SetCellInt(sheet, "B2", int64(calendar.january)),
				file.SetCellStyle(sheet, "B2", "B3", style),
				file.SetCellInt(sheet, "H2", int64(calendar.january)),
				file.SetCellInt(sheet, "I2", int64(calendar.january+59)),
				file.SetCellStyle(sheet, "F2", "F3", style),
				file.SetCellStyle(sheet, "H2", "I2", style),
			} {
				if err != nil {
					t.Fatal(err)
				}
			}
			start, end := strconv.Itoa(calendar.january), strconv.Itoa(calendar.january+365)
			stop := "stop"
			for _, validation := range []excelize.DataValidation{
				{Sqref: "B2:B3", Type: "date", Operator: "between", Formula1: start, Formula2: end, ShowErrorMessage: true, ErrorStyle: &stop},
				{Sqref: "C2", Type: "date", Operator: "notBetween", Formula1: start, Formula2: end, AllowBlank: true, ShowErrorMessage: true, ErrorStyle: &stop},
				{Sqref: "D2", Type: "date", Operator: "notEqual", Formula1: start, ShowErrorMessage: true, ErrorStyle: &stop},
				{Sqref: "E2:E3", Type: "list", Formula1: `"North,South"`, AllowBlank: true},
				{Sqref: "F2:F3", Type: "date", Operator: "between", Formula1: "$H$2", Formula2: "$I$2", ShowErrorMessage: true, ErrorStyle: &stop},
				{Sqref: "G2", Type: "date", Operator: "lessThan", Formula1: "$I$2", ShowErrorMessage: true, ErrorStyle: &stop},
				{Sqref: "G3", Type: "date", Operator: "between", Formula1: start, Formula2: "$I$2", ShowErrorMessage: true, ErrorStyle: &stop},
			} {
				if err := file.AddDataValidation(sheet, &validation); err != nil {
					t.Fatal(err)
				}
			}
			if err := file.SaveAs(original); err != nil {
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			native := resaveWithLibreOffice(t, executable, original, filter)
			book := openWorkbook(t, native)
			assertRules := func(session *xlsx.Session) {
				t.Helper()
				if session.Snapshot().Date1904 != calendar.date1904 {
					t.Fatal("changed workbook date system")
				}
				cells, err := session.ReadRange(sheet, "B2:G3")
				if err != nil {
					t.Fatal(err)
				}
				rules := map[string]xlsx.DataValidation{}
				for _, rule := range cells.Validations {
					rules[rule.Range] = rule
				}
				between := rules["B2:B3"]
				if len(rules) != 7 || between.Type != "date" || between.Operator != "between" ||
					!between.ShowErrorMessage || between.Formula1 != start || between.Formula2 != end ||
					between.Date1904 != calendar.date1904 || rules["C2"].Operator != "notBetween" ||
					rules["D2"].Operator != "notEqual" || rules["E2:E3"].Formula1 != `"North,South"` {
					t.Fatalf("Calc changed DATE validation or neighboring list: %+v", rules)
				}
				referenced, single, mixed := rules["F2:F3"], rules["G2"], rules["G3"]
				if referenced.Type != "date" || referenced.Operator != "between" || !referenced.ShowErrorMessage ||
					referenced.Formula1 != "$H$2" || referenced.Formula2 != "$I$2" ||
					single.Type != "date" || single.Operator != "lessThan" || single.Formula1 != "$I$2" ||
					mixed.Type != "date" || mixed.Formula1 != start || mixed.Formula2 != "$I$2" {
					t.Fatalf("Calc changed the referenced date rules: %+v", rules)
				}
			}
			assertRules(book)
			set := func(cell string, value any) xlsx.Operation {
				return xlsx.Operation{Type: "set_cell", Sheet: sheet, Cell: cell, Value: value}
			}
			reject := func(session *xlsx.Session, path string, ops ...xlsx.Operation) {
				t.Helper()
				rev, raw := session.Snapshot().Revision, documentBytes(t, path)
				if _, err := session.Apply(rev, "office-qa", ops); !errors.Is(err, xlsx.ErrDataValidation) ||
					rev != session.Snapshot().Revision || !bytes.Equal(raw, documentBytes(t, path)) {
					t.Fatalf("date validation reject changed workbook or revision: %v", err)
				}
			}
			leap := calendar.january + 59
			for _, value := range []any{calendar.january - 1, calendar.january + 366, strconv.Itoa(leap), "2024-02-29",
				"2024-02-30", "2024-02-29T12:00:00", true, nil} {
				reject(book, native, set("B2", value))
			}
			reject(book, native, xlsx.Operation{Type: "set_formula", Sheet: sheet, Cell: "B2", Formula: "DATE(2024,2,29)"})
			reject(book, native, xlsx.Operation{Type: "paste_range", Sheet: sheet, Range: "B2:B3", Cells: [][]xlsx.CellInput{{{Value: leap}}, {{Value: "2024-02-29"}}}})
			reject(book, native, set("C2", calendar.january+1))
			reject(book, native, set("D2", calendar.january))
			reject(book, native, xlsx.Operation{Type: "delete_data_validation", Sheet: sheet, Range: "B2:B3"})
			reject(book, native, set("F2", leap+1))
			reject(book, native, set("G2", leap))
			reject(book, native, set("G3", leap+1))
			reject(book, native, set("F2", leap), set("H2", "2024-01-01"))
			reject(book, native, set("I2", nil), set("F2", leap))
			reject(book, native, set("H2", leap+2), set("F2", leap))
			reject(book, native, xlsx.Operation{Type: "set_formula", Sheet: sheet, Cell: "H2", Formula: "1+1"}, set("F2", leap))
			if _, err := book.Apply(book.Snapshot().Revision, "office-qa", []xlsx.Operation{set("F2", leap+1), set("I2", leap+1)}); err != nil {
				t.Fatalf("target must use the final referenced date regardless of batch order: %v", err)
			}
			applyWorkbook(t, book, set("G2", leap))
			applyWorkbook(t, book, set("G3", leap+1))
			applyWorkbook(t, book, set("C2", calendar.january-1))
			applyWorkbook(t, book, set("C2", nil))
			applyWorkbook(t, book, set("D2", calendar.january+1))
			// The native DATE condition compares serials, including fractional time.
			applyWorkbook(t, book, xlsx.Operation{Type: "paste_range", Sheet: sheet, Range: "B2:B3",
				Cells: [][]xlsx.CellInput{{{Value: leap}}, {{Value: float64(leap) + 0.5}}}})
			resaved := resaveWithLibreOffice(t, executable, native, filter)
			reopened := openWorkbook(t, resaved)
			assertRules(reopened)
			checkCell(t, reopened, sheet, "B2", "2024-02-29")
			checkCell(t, reopened, sheet, "B3", "2024-02-29")
			checkCell(t, reopened, sheet, "F2", "2024-03-01")
			checkCell(t, reopened, sheet, "I2", "2024-03-01")
			witness, err := excelize.OpenFile(resaved)
			if err != nil {
				t.Fatal(err)
			}
			defer witness.Close()
			for _, expected := range []struct{ cell, value string }{{"B2", strconv.Itoa(leap)}, {"B3", strconv.Itoa(leap) + ".5"}} {
				value, err := witness.GetCellValue(sheet, expected.cell, excelize.Options{RawCellValue: true})
				kind, kindErr := witness.GetCellType(sheet, expected.cell)
				if err != nil || kindErr != nil || value != expected.value || kind != excelize.CellTypeNumber {
					t.Fatalf("changed DATE storage on %s: %q %v %v %v", expected.cell, value, kind, err, kindErr)
				}
			}
			reject(reopened, resaved, set("B2", calendar.january-1))
			reject(reopened, resaved, set("F2", leap+2))
		})
	}
}
