package docx

import "strings"

// Writer adds compatibility declarations and serializes supported PAGE fields
// as runs. Project these without granting the part replacement capability.
func importedHeaderPreview(root *node) headerFooterContent {
	for _, attr := range root.attrs {
		if isNamespaceAttribute(attr) {
			continue
		}
		if attr.Name.Space != markupCompatNS || attr.Name.Local != "Ignorable" {
			return headerFooterContent{}
		}
	}
	if len(root.children) > 100 {
		return headerFooterContent{}
	}
	var lines []string
	var preview headerFooterContent
	for _, paragraph := range root.children {
		if !paragraph.is("p") || !onlyNamespaceAttributes(paragraph) || strings.TrimSpace(paragraph.text.String()) != "" ||
			!plainComplexFieldParagraph(paragraph) {
			return headerFooterContent{}
		}
		runs := paragraph.children
		if len(runs) != 0 && runs[0].is("pPr") {
			runs = runs[1:]
		}
		if len(runs) == 0 {
			continue
		}
		field := importedHeaderField(runs)
		if field == "" {
			texts, line := plainTextRunNodes(runs)
			if len(texts) > 0 && (!preview.pageNumber && !preview.totalPages || line == "") {
				if line != "" {
					lines = append(lines, line)
				}
				continue
			}
			// An empty paragraph or formatting-only run adds no preview text.
			if emptyHeaderRuns(runs) {
				continue
			}
			return headerFooterContent{}
		}
		switch field {
		case "PAGE":
			if preview.pageNumber || preview.totalPages {
				return headerFooterContent{}
			}
			preview.pageNumber = true
		case "NUMPAGES":
			if preview.totalPages {
				return headerFooterContent{}
			}
			preview.totalPages = true
		default:
			if preview.pageNumber || preview.totalPages {
				return headerFooterContent{}
			}
			preview.pageNumber, preview.totalPages, preview.compactPageNumbers = true, true, true
		}
	}
	preview.text = strings.Join(lines, "\n")
	if !validInlineText(preview.text) {
		return headerFooterContent{}
	}
	return preview
}

func emptyHeaderRuns(runs []*node) bool {
	for _, run := range runs {
		if !run.is("r") || strings.TrimSpace(run.text.String()) != "" ||
			(len(run.children) != 0 && (len(run.children) != 1 || !run.children[0].is("rPr"))) {
			return false
		}
	}
	return true
}

func importedHeaderField(runs []*node) string {
	if len(runs) == 5 {
		return importedHeaderPageField(runs)
	}
	if len(runs) <= 10 || len(runs) > 14 || importedHeaderPageField(runs[:5]) != "PAGE" ||
		importedHeaderPageField(runs[len(runs)-5:]) != "NUMPAGES" {
		return ""
	}
	if _, separator := plainTextRunNodes(runs[5 : len(runs)-5]); separator == " / " {
		return "PAGE / NUMPAGES"
	}
	return ""
}

func importedHeaderPageField(runs []*node) string {
	for index, kind := range []string{"begin", "separate", "end"} {
		marker := singleFieldRun(runs[index*2], "fldChar")
		if marker == nil || marker.attr("fldCharType") != kind || strings.TrimSpace(marker.text.String()) != "" {
			return ""
		}
		for _, attr := range marker.attrs {
			if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "fldCharType") {
				return ""
			}
		}
	}
	instruction := singleFieldRun(runs[1], "instrText")
	result := singleFieldRun(runs[3], "t")
	if instruction == nil || !plainTextAttributes(instruction) || result == nil || !plainTextAttributes(result) ||
		!validText(result.text.String()) {
		return ""
	}
	command := strings.ToUpper(strings.TrimSpace(instruction.text.String()))
	if command == "PAGE" || command == "NUMPAGES" {
		return command
	}
	return ""
}
