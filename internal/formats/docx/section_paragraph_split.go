package docx

import "fmt"

func sectionEndingSplitRun(paragraph *node, data []byte) *node {
	props := paragraph.child("pPr")
	closing := props.child("sectPr")
	if closing == nil || countChild(props, "sectPr") != 1 || closing.has("sectPrChange") ||
		len(paragraph.children) != 2 || paragraph.children[0] != props ||
		!structuralParagraphContents(paragraph, data, "", closing) {
		return nil
	}
	run := paragraph.children[1]
	if !splittableTextRun(run) {
		return nil
	}
	return run
}

func splitSectionEndingParagraph(data []byte, t target, op Operation, ids paragraphIDs) (replacement, error) {
	if !t.splitSectionParagraph {
		return replacement{}, fmt.Errorf("protected DOCX section-ending paragraph")
	}
	props := t.paragraph.child("pPr")
	closing := props.child("sectPr")
	leftProps := make([]byte, 0, props.end-props.start-(closing.end-closing.start))
	leftProps = append(leftProps, data[props.start:closing.start]...)
	leftProps = append(leftProps, data[closing.end:props.end]...)
	// The original section settings belong to the right paragraph and the
	// original paragraph identity and formatting stay with the left text.
	return splitParagraphText(data, t, op, ids, paragraphSplitProperties{left: leftProps})
}

func layoutStartingSplitRun(paragraph *node, data []byte) *node {
	props := paragraph.child("pPr")
	marker := props.child("pageBreakBefore")
	if marker == nil || countChild(props, "pageBreakBefore") != 1 ||
		len(marker.children) != 0 || marker.text.Len() != 0 ||
		!onOff(marker.attr("val"), true) || len(paragraph.children) != 2 || paragraph.children[0] != props {
		return nil
	}
	hasValue := false
	for _, attr := range marker.attrs {
		if isNamespaceAttribute(attr) {
			continue
		}
		if attr.Name.Space != wordNS || attr.Name.Local != "val" || hasValue {
			return nil
		}
		hasValue = true
	}
	run := paragraph.children[1]
	if !splittableTextRun(run) || !structuralParagraphContents(paragraph, data, "", marker) {
		return nil
	}
	return run
}

func layoutEndingSplitRun(paragraph, marker *node, data []byte) *node {
	if marker == nil {
		return nil
	}
	children := paragraph.children
	if len(children) > 0 && children[0].is("pPr") {
		children = children[1:]
	}
	// A separate trailing run can be carried raw without rewriting break
	// attributes, run formatting, or the paragraph's namespace bindings.
	if len(children) != 2 || children[1] != marker.parent || !splittableTextRun(children[0]) ||
		len(marker.children) != 0 || marker.text.Len() != 0 {
		return nil
	}
	markerRun := children[1]
	if len(markerRun.children) != 1 && (len(markerRun.children) != 2 || !markerRun.children[0].is("rPr")) {
		return nil
	}
	if !structuralParagraphContents(paragraph, data, "", marker) {
		return nil
	}
	return children[0]
}

func splitLayoutParagraph(data []byte, t target, op Operation, ids paragraphIDs) (replacement, error) {
	if !t.splitLayoutParagraph {
		return replacement{}, fmt.Errorf("protected DOCX page or column break paragraph")
	}
	var properties paragraphSplitProperties
	if t.leadingSplitPageBreak {
		props := t.paragraph.child("pPr")
		marker := props.child("pageBreakBefore")
		var suppression string
		if t.inheritedSplitPageBreak {
			// The cloned paragraph still uses its original style. Override
			// a style-level break so the new paragraph stays on this page.
			var err error
			suppression, err = patchProperty(marker, data, "pageBreakBefore", map[string]string{"val": "0"}, nil)
			if err != nil {
				return replacement{}, err
			}
		}
		properties.right = make([]byte, 0, props.end-props.start+len(suppression))
		properties.right = append(properties.right, data[props.start:marker.start]...)
		properties.right = append(properties.right, suppression...)
		properties.right = append(properties.right, data[marker.end:props.end]...)
	}
	return splitParagraphText(data, t, op, ids, properties)
}
