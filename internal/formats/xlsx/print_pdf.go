package xlsx

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/qtaghdi/foloom/internal/localoffice"
	"github.com/xuri/excelize/v2"
)

var (
	ErrPrintUnsupported = errors.New("XLSX print settings or contents need manual review in a spreadsheet app")
	printFunction       = regexp.MustCompile(`(?i)([\p{L}_][\p{L}\p{N}_.]*)\s*\(`)
)

type PrintSheet struct {
	Name        string `json:"name"`
	Area        string `json:"area"`
	Titles      string `json:"titles"`
	Orientation string `json:"orientation"`
	Paper       int    `json:"paper"`
	Scale       *uint  `json:"scale,omitempty"`
	FitWidth    *int   `json:"fitWidth,omitempty"`
	FitHeight   *int   `json:"fitHeight,omitempty"`
}

type PrintPlan struct {
	Sheets      []PrintSheet `json:"sheets"`
	HasFormulas bool         `json:"hasFormulas"`
	HasDrawings bool         `json:"hasDrawings"`
}

func InspectPrintPlan(content []byte) (PrintPlan, error) {
	var plan PrintPlan
	if err := validateWorkbookBytes(content, defaultPackageLimits()); err != nil {
		return plan, err
	}
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return plan, err
	}
	if hasAdvancedExternalData(archive) || localoffice.ValidateStaticPackage(archive) != nil {
		return plan, ErrPrintUnsupported
	}
	for _, part := range archive.File {
		name := strings.ToLower(part.Name)
		if strings.HasPrefix(name, "xl/drawings/") || strings.HasPrefix(name, "xl/charts/") {
			plan.HasDrawings = true
		}
		if strings.HasPrefix(name, "xl/") && strings.HasSuffix(name, ".xml") {
			if err := inspectPrintXML(part, &plan); err != nil {
				return plan, err
			}
		}
	}

	workbook, err := excelize.OpenReader(bytes.NewReader(content))
	if err != nil {
		return plan, err
	}
	defer workbook.Close()
	names := workbook.GetDefinedName()
	for _, sheet := range workbook.GetSheetList() {
		visible, err := workbook.GetSheetVisible(sheet)
		if err != nil {
			return PrintPlan{}, err
		}
		if !visible {
			continue
		}
		layout, err := workbook.GetPageLayout(sheet)
		if err != nil {
			return PrintPlan{}, err
		}
		props, err := workbook.GetSheetProps(sheet)
		if err != nil {
			return PrintPlan{}, err
		}
		item := PrintSheet{Name: sheet, Orientation: *layout.Orientation, Paper: *layout.Size}
		if props.FitToPage != nil && *props.FitToPage {
			item.FitWidth, item.FitHeight = layout.FitToWidth, layout.FitToHeight
		} else {
			item.Scale = layout.AdjustTo
		}
		for _, name := range names {
			if name.Scope != sheet {
				continue
			}
			switch name.Name {
			case "_xlnm.Print_Area":
				item.Area = name.RefersTo
			case "_xlnm.Print_Titles":
				item.Titles = name.RefersTo
			}
		}
		plan.Sheets = append(plan.Sheets, item)
	}
	if len(plan.Sheets) == 0 {
		return PrintPlan{}, ErrPrintUnsupported
	}
	return plan, nil
}

func inspectPrintXML(part *zip.File, plan *PrintPlan) error {
	stream, err := part.Open()
	if err != nil {
		return ErrPrintUnsupported
	}
	defer stream.Close()
	decoder := xml.NewDecoder(stream)
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return ErrPrintUnsupported
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "f", "formula", "formula1", "formula2", "definedName":
			var formula string
			if err := decoder.DecodeElement(&formula, &start); err != nil || !localPrintFormula(formula) {
				return ErrPrintUnsupported
			}
			plan.HasFormulas = plan.HasFormulas || start.Name.Local == "f"
		}
	}
}

// Allow only local functions for Calc export. Structured/external references
// and extension or add-in functions need review in the original app.
func localPrintFormula(formula string) bool {
	if len(formula) > 16<<10 || strings.ContainsAny(formula, "[]|#\\") || strings.Contains(formula, "://") {
		return false
	}
	for _, call := range printFunction.FindAllStringSubmatch(formula, -1) {
		switch strings.ToUpper(call[1]) {
		case "SUM", "AVERAGE", "MIN", "MAX", "COUNT", "COUNTA", "IF", "IFERROR", "AND", "OR", "NOT", "ROUND", "ROUNDUP", "ROUNDDOWN", "ABS", "SUBTOTAL", "PRODUCT", "SUMIF", "COUNTIF", "DATE", "YEAR", "MONTH", "DAY":
		default:
			return false
		}
	}
	return true
}

// RenderPrintPDF renders the exact committed workbook in a private copy.
// The caller publishes or downloads the separate result after success.
func RenderPrintPDF(ctx context.Context, content []byte) ([]byte, error) {
	plan, err := InspectPrintPlan(content)
	if err != nil {
		return nil, err
	}
	if plan.HasFormulas {
		content, _, err = clearFormulaCaches(content)
		if err != nil {
			return nil, err
		}
	}
	return localoffice.RenderPDF(ctx, content, ".xlsx", "calc_pdf_Export")
}

// ExportPrintPDF publishes a complete PDF to a new local path, without opening
// the original workbook in Calc or replacing an existing output.
func ExportPrintPDF(ctx context.Context, source, destination string) error {
	if !strings.EqualFold(filepath.Ext(source), ".xlsx") || !strings.EqualFold(filepath.Ext(destination), ".pdf") {
		return errors.New("choose an XLSX source and a new PDF destination")
	}
	if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		return errors.New("choose a PDF destination that does not exist")
	}
	current, err := loadWorkbookSource(source)
	if err != nil {
		return err
	}
	pdf, err := RenderPrintPDF(ctx, current.content)
	if err != nil {
		return err
	}
	return localoffice.PublishPDF(ctx, destination, pdf)
}
