package xlsx

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strings"
)

const maxFeatureScanBytes = 8 << 20

var worksheetFormulaElement = regexp.MustCompile(`<(?:[[:alnum:]_.-]+:)?f[[:space:]/>]`)

// inspectFeatureWarnings detects preserved XLSX features that the browser does
// not render completely. The warning prevents visual absence from being
// mistaken for data loss while Excelize continues to preserve the package.
func inspectFeatureWarnings(content []byte) ([]FeatureWarning, bool, error) {
	reader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, false, fmt.Errorf("inspect workbook features: %w", err)
	}

	detected := map[string]bool{externalDataFeature: hasAdvancedExternalData(reader)}
	hasFormulas := false
	for _, entry := range reader.File {
		name := strings.ToLower(entry.Name)
		switch {
		case strings.HasPrefix(name, "xl/charts/"):
			detected["charts"] = true
		case strings.HasPrefix(name, "xl/media/"):
			detected["images"] = true
		case strings.HasPrefix(name, "xl/externallinks/"):
			detected["external links"] = true
		case strings.HasSuffix(name, "vbaproject.bin"):
			detected["macros"] = true
		}
		if !strings.HasPrefix(name, "xl/worksheets/") || !strings.HasSuffix(name, ".xml") {
			continue
		}
		file, openErr := entry.Open()
		if openErr != nil {
			return nil, false, fmt.Errorf("inspect workbook feature part %s: %w", entry.Name, openErr)
		}
		content, readErr := io.ReadAll(io.LimitReader(file, maxWorkbookPartBytes))
		closeErr := file.Close()
		if readErr != nil {
			return nil, false, fmt.Errorf("read workbook feature part %s: %w", entry.Name, readErr)
		}
		if closeErr != nil {
			return nil, false, fmt.Errorf("close workbook feature part %s: %w", entry.Name, closeErr)
		}
		if bytes.Contains(content, []byte("<conditionalFormatting")) {
			detected["conditional formatting"] = true
		}
		if bytes.Contains(content, []byte("<dataValidations")) {
			detected["data validation"] = true
		}
		if worksheetFormulaElement.Match(content) {
			hasFormulas = true
			detected["formula calculation"] = true
		}
	}

	features := []string{"formula calculation", "charts", "images", "conditional formatting", "data validation", "external links", "macros", externalDataFeature}
	messages := map[string]string{
		"formula calculation":    "formula expressions are stored; potentially stale formula values are removed after edits, and browser results are previews until native recalculation",
		"charts":                 "basic charts can be created and their series ranges edited; supported previews can be moved, resized, or deleted",
		"images":                 "images can be moved, resized, or deleted in the browser and are written back to the workbook",
		"conditional formatting": "conditional formatting is preserved, with common cell, text, rank, color scale, and data bar rules rendered in the browser",
		"data validation":        "data validation is preserved, with inline and range lists, numeric rules with literals or fixed cell references, literal date rules, and custom formulas active in the browser",
		"external links":         "external links are preserved but are not opened or evaluated by the browser",
		externalDataFeature:      externalDataReadOnlyMessage,
		"macros":                 "macros are preserved when possible but are never executed",
	}
	warnings := make([]FeatureWarning, 0, len(features))
	for _, feature := range features {
		if detected[feature] {
			warnings = append(warnings, FeatureWarning{
				Feature: feature,
				Message: messages[feature],
			})
		}
	}
	return warnings, hasFormulas, nil
}
