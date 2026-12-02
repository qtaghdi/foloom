package docx

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

func trailingNoteSplitRun(paragraph *node) *node {
	children := paragraph.children
	if len(children) != 0 && children[0].is("pPr") {
		children = children[1:]
	}
	if len(children) < 2 {
		return nil
	}
	run := children[0]
	if !splittableTextRun(run) {
		return nil
	}
	for _, marker := range children[1:] {
		if plainBodyNoteReference(marker) == nil {
			return nil
		}
	}
	return run
}

func splittableTextRun(run *node) bool {
	if !run.is("r") || len(run.children) > 2 || len(run.children) == 2 && !run.children[0].is("rPr") {
		return false
	}
	text := run.child("t")
	return text != nil && validText(text.text.String()) && utf8.RuneCountInString(text.text.String()) >= 2
}

func splitNoteParagraph(data []byte, t target, op Operation, ids paragraphIDs) (replacement, error) {
	if !t.splitNoteParagraph {
		return replacement{}, fmt.Errorf("protected DOCX note paragraph")
	}
	return splitParagraphText(data, t, op, ids, paragraphSplitProperties{})
}

type paragraphSplitProperties struct {
	left, right []byte
}

func splitParagraphText(data []byte, t target, op Operation, ids paragraphIDs, properties paragraphSplitProperties) (replacement, error) {
	if !validText(op.Text) || op.ExpectedText != t.text ||
		op.Text == "" || op.Text == t.text || !strings.HasPrefix(t.text, op.Text) {
		return replacement{}, fmt.Errorf("DOCX paragraph requires a split within the original text")
	}
	n := t.run.child("t")
	left, err := replaceTextNode(data, n, op.Text)
	if err != nil {
		return replacement{}, err
	}
	right, err := replaceTextNode(data, n, strings.TrimPrefix(t.text, op.Text))
	if err != nil {
		return replacement{}, err
	}
	id, err := ids.reserve()
	if err != nil {
		return replacement{}, err
	}
	p := t.paragraph
	open, close := newParagraphOpening(p, data, id)
	var result strings.Builder
	if properties.left == nil {
		result.Write(data[p.start:left.start])
	} else {
		after := p.inner
		if props := p.child("pPr"); props != nil {
			after = props.end
		}
		result.Write(data[p.start:p.inner])
		result.Write(properties.left)
		result.Write(data[after:left.start])
	}
	result.Write(left.data)
	result.Write(data[left.end:t.run.end])
	result.Write(data[p.endStart:p.end])
	result.WriteString(open)
	// Only paragraph properties and the split run are cloned on the right.
	// Earlier text runs have already been written to the left paragraph.
	firstRun := p.children[0]
	props := p.child("pPr")
	if firstRun == props {
		firstRun = p.children[1]
	}
	if properties.right == nil {
		result.Write(data[p.inner:firstRun.start])
	} else {
		result.Write(data[p.inner:props.start])
		result.Write(properties.right)
		result.Write(data[props.end:firstRun.start])
	}
	result.Write(data[t.run.start:right.start])
	result.Write(right.data)
	// The original markers and their whitespace occur only in the new paragraph.
	result.Write(data[right.end:p.endStart])
	result.WriteString(close)
	if result.Len() > maxPartBytes {
		return replacement{}, fmt.Errorf("DOCX paragraph split exceeds the XML size limit")
	}
	return replacement{start: p.start, end: p.end, data: []byte(result.String())}, nil
}
