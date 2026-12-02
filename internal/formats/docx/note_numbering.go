package docx

import "strconv"

const maxNoteNumber = 2147483647

// Number only automatic note markers whose references can be matched to
// unique note IDs and to unambiguous body sections in document order.
func sectionNoteLabels(kind string, body, settings *node, notes map[string]bool) map[string]string {
	property := kind + "Pr"
	final := body.child("sectPr")
	if sectionChildCount(body, "sectPr") > 1 || sectionChildCount(settings, property) > 1 {
		return nil
	}
	documentProperties := settings.child(property)
	if !unambiguousNoteNumbering(documentProperties) {
		return nil
	}
	for id := range notes {
		value, err := strconv.ParseInt(id, 10, 32)
		if err != nil || value < 1 || id != strconv.FormatInt(value, 10) {
			return nil
		}
	}

	labels := map[string]string{}
	usedIDs := map[string]bool{}
	var references []string
	var number int64
	finish := func(section *node) bool {
		if sectionChildCount(section, property) > 1 || section.child("sectPrChange") != nil ||
			section != nil && section.has(kind+"Reference") {
			return false
		}
		format, start, restart, ok := noteNumberingOptions(kind, documentProperties, section.child(property))
		if !ok {
			return false
		}
		if restart || number == 0 && len(references) > 0 {
			number = int64(start)
		}
		for _, id := range references {
			if number > maxNoteNumber {
				return false
			}
			label := formatListNumber(int(number), format)
			if label == "" || format == "bullet" {
				return false
			}
			labels[id] = label
			number++
		}
		references = references[:0]
		return true
	}

	var visit func(*node) bool
	visit = func(n *node) bool {
		if n.is("sectPr") {
			// A paragraph's boundary applies after all its own references.
			props := n.parent
			paragraph := props.parent
			return props.is("pPr") && paragraph != nil && paragraph.is("p") && paragraph.parent == body &&
				sectionChildCount(paragraph, "pPr") == 1 && sectionChildCount(props, "sectPr") == 1
		}
		if n.is(kind + "Reference") {
			run := n.parent
			id := attribute(n, wordNS, "id")
			custom := attribute(n, wordNS, "customMarkFollows")
			if usedIDs[id] || !notes[id] ||
				!run.is("r") || !run.parent.is("p") || run.parent.parent != body ||
				!(len(run.children) == 1 || len(run.children) == 2 && run.child("rPr") != nil) ||
				(custom != "" && custom != "0" && custom != "false" && custom != "off") {
				return false
			}
			references = append(references, id)
			usedIDs[id] = true
		}
		for _, child := range n.children {
			if !visit(child) {
				return false
			}
		}
		return true
	}
	for index, block := range body.children {
		if block == final {
			if index != len(body.children)-1 {
				return nil
			}
			break
		}
		if !visit(block) {
			return nil
		}
		if block.is("p") {
			if boundary := block.child("pPr").child("sectPr"); boundary != nil && !finish(boundary) {
				return nil
			}
		}
	}
	if !finish(final) {
		return nil
	}
	return labels
}

func unambiguousNoteNumbering(properties *node) bool {
	return sectionChildCount(properties, "numFmt") <= 1 && sectionChildCount(properties, "numStart") <= 1 &&
		sectionChildCount(properties, "numRestart") <= 1
}

func noteNumberingOptions(kind string, document, section *node) (format string, start int, restart bool, ok bool) {
	if !unambiguousNoteNumbering(section) {
		return "", 0, false, false
	}
	option := func(name string) *node {
		if local := section.child(name); local != nil {
			return local
		}
		return document.child(name)
	}
	format = "decimal"
	if kind == "endnote" {
		format = "lowerRoman"
	}
	if n := option("numFmt"); n != nil {
		format = attribute(n, wordNS, "val")
		if attribute(n, wordNS, "format") != "" {
			return "", 0, false, false
		}
	}
	if n := option("numRestart"); n != nil {
		switch attribute(n, wordNS, "val") {
		case "continuous":
		case "eachSect":
			restart = true
		default:
			return "", 0, false, false
		}
	}
	start = 1
	if n := option("numStart"); n != nil {
		value := previewNumber(attribute(n, wordNS, "val"), 1, maxNoteNumber)
		if value == nil {
			return "", 0, false, false
		}
		start = *value
	}
	return format, start, restart, true
}
