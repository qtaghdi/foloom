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
	return splitParagraphText(data, t, op, ids, leftProps)
}
