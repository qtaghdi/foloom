package docx

import (
	"bytes"
	"strings"
)

type nativeCaptionList struct {
	kind, text  string
	first, last *node
}

func writerCaptionInstruction(code string) string {
	words := wordFieldTokens.FindAllString(strings.ToUpper(code), -1)
	if len(words) < 3 || len(words) > 5 || words[0] != "TOC" || words[1] != `\C` {
		return ""
	}
	if len(words) == 4 && words[3] != `\H` && words[3] != `\Z` ||
		len(words) == 5 && !(words[3] == `\H` && words[4] == `\Z` || words[3] == `\Z` && words[4] == `\H`) {
		return ""
	}
	switch strings.Trim(words[2], `"`) {
	case "FIGURE":
		return "figure_list"
	case "TABLE":
		return "table_list"
	default:
		return ""
	}
}

// Writer may serialize the unpaginated cache as several text and break runs in
// one paragraph. Only uniform runs can be rebuilt without losing their format.
func writerCaptionList(paragraph *node, data []byte) *nativeCaptionList {
	if !paragraph.is("p") || !paragraph.parent.is("body") || !plainComplexFieldParagraph(paragraph) ||
		!paragraph.has("fldChar") || bytes.Contains(data[paragraph.start:paragraph.end], []byte("<!--")) {
		return nil
	}
	runs := tocParagraphRuns(paragraph)
	if len(runs) < 5 || !tocFieldMarker(runs[0], "begin") || !tocFieldMarker(runs[len(runs)-1], "end") {
		return nil
	}
	var code strings.Builder
	next := 1
	for next < len(runs)-2 {
		part := singleFieldRun(runs[next], "instrText")
		if part == nil {
			break
		}
		if !plainTextAttributes(part) || code.Len()+part.text.Len() > 1024 {
			return nil
		}
		code.WriteString(part.text.String())
		next++
	}
	kind := writerCaptionInstruction(code.String())
	if kind == "" || !tocFieldMarker(runs[next], "separate") {
		return nil
	}
	cache := runs[next+1 : len(runs)-1]
	if len(cache) == 0 {
		return nil
	}
	format := func(run *node) []byte {
		if props := run.child("rPr"); props != nil {
			return data[props.start:props.end]
		}
		return nil
	}
	originalFormat := format(cache[0])
	originalOpening := data[cache[0].start:cache[0].inner]
	var text strings.Builder
	for _, run := range cache {
		if !run.is("r") || !onlyNamespaceAttributes(run) || strings.TrimSpace(run.text.String()) != "" ||
			!bytes.Equal(data[run.start:run.inner], originalOpening) || !bytes.Equal(format(run), originalFormat) || run.has("fldChar") {
			return nil
		}
		items := run.children
		if len(items) > 0 && items[0].is("rPr") {
			items = items[1:]
		}
		if len(items) == 0 {
			return nil
		}
		for _, item := range items {
			switch {
			case plainLineBreak(item):
				text.WriteByte('\n')
			case tocTextItem(item, "t"):
				text.WriteString(item.text.String())
			default:
				return nil
			}
			if text.Len() > maxTextBytes {
				return nil
			}
		}
	}
	content := text.String()
	if !validInlineText(content) {
		return nil
	}
	return &nativeCaptionList{kind, content, cache[0], cache[len(cache)-1]}
}

func (n *nativeCaptionList) replace(data []byte, value string) []replacement {
	if value == n.text {
		return nil
	}
	first := n.first
	start := first.inner
	if props := first.child("rPr"); props != nil {
		start = props.end
	}
	return []replacement{{start: start, end: n.last.end, data: []byte(inlineXML(value) + string(data[first.endStart:first.end]))}}
}
