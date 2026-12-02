package pptx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
)

const (
	maxNotesSlideBytes  = 32 << 10
	maxNotesDeckBytes   = 128 << 10
	maxWritableNotesXML = 384 << 10
)

type SpeakerNotes struct {
	Runs     []string `json:"runs"`
	Editable bool     `json:"editable"`
}

type SpeakerNotesEdit struct {
	Run          int    `json:"run" jsonschema:"One-based speaker notes text run"`
	ExpectedText string `json:"expectedText" jsonschema:"Previous text from the current document revision"`
	Text         string `json:"text" jsonschema:"Replacement plain text for this run"`
}

type notesPart struct {
	name     string
	runs     []textRun
	editable bool
	rawSize  int
}

func uniqueRelatedPart(rels []relationship, name, kind string) string {
	var target string
	for _, rel := range rels {
		if rel.Type != officeRelNS+"/"+kind {
			continue
		}
		resolved, err := relationshipTarget(path.Dir(name), rel)
		if err != nil || target != "" {
			return ""
		}
		target = resolved
	}
	return target
}

func attachSpeakerNotes(parts map[string]*zip.File, slides []slidePart) {
	owners := make(map[string]int)
	for i := range slides {
		slide := &slides[i]
		rels, err := readRelationships(parts[partRelationshipsName(slide.name)])
		if err != nil {
			continue
		}
		for _, rel := range rels {
			if rel.Type == officeRelNS+"/notesSlide" {
				if target, err := relationshipTarget(path.Dir(slide.name), rel); err == nil {
					owners[target]++
				}
			}
		}
		slide.notes.name = uniqueRelatedPart(rels, slide.name, "notesSlide")
	}
	var resultBytes int
	for i := range slides {
		slide := &slides[i]
		if slide.notes.name == "" || resultBytes >= maxNotesDeckBytes {
			continue
		}
		raw, err := readPart(parts[slide.notes.name], 512<<10)
		if err != nil {
			continue
		}
		runs := scanSpeakerNotes(raw)
		if len(runs) == 0 {
			continue
		}
		size := 0
		supported := true
		for _, run := range runs {
			size += len(run.text)
			supported = supported && validText(run.text)
		}
		if size > maxNotesSlideBytes || resultBytes+size > maxNotesDeckBytes {
			continue
		}
		resultBytes += size
		slide.notes.runs = runs
		slide.notes.rawSize = len(raw)
		rels, err := readRelationships(parts[partRelationshipsName(slide.notes.name)])
		slide.notes.editable = supported && len(raw) <= maxWritableNotesXML && err == nil && owners[slide.notes.name] == 1 &&
			uniqueRelatedPart(rels, slide.notes.name, "slide") == slide.name
	}
}

func scanSpeakerNotes(data []byte) []textRun {
	return scanNotesText(data, false)
}

func scanNotesText(data []byte, includeTextBoxes bool) []textRun {
	shapePath := []xml.Name{{Space: presentationNS, Local: "notes"}, {Space: presentationNS, Local: "cSld"},
		{Space: presentationNS, Local: "spTree"}, {Space: presentationNS, Local: "sp"}}
	placeholderPath := []xml.Name{{Space: presentationNS, Local: "nvSpPr"}, {Space: presentationNS, Local: "nvPr"}, {Space: presentationNS, Local: "ph"}}
	textPath := []xml.Name{{Space: presentationNS, Local: "txBody"}, {Space: drawingNS, Local: "p"},
		{Space: drawingNS, Local: "r"}, {Space: drawingNS, Local: "t"}}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var stack []xml.Name
	var shapeRuns, bodyRuns, textBoxes []textRun
	var bodies int
	var inShape, isBody, hasPlaceholder bool
	var current *textRun
	var value strings.Builder
	for {
		start := int(decoder.InputOffset())
		item, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil
		}
		switch node := item.(type) {
		case xml.StartElement:
			if current != nil || len(stack) >= 64 {
				return nil
			}
			stack = append(stack, node.Name)
			if slices.Equal(stack, shapePath) {
				inShape, isBody, hasPlaceholder, shapeRuns = true, false, false, nil
			} else if inShape {
				relative := stack[len(shapePath):]
				if slices.Equal(relative, placeholderPath) {
					hasPlaceholder = true
					for _, attr := range node.Attr {
						isBody = isBody || (attr.Name == (xml.Name{Local: "type"}) && attr.Value == "body")
					}
				} else if slices.Equal(relative, textPath) {
					end := int(decoder.InputOffset())
					if end-start > 2 && data[end-2] != '/' {
						current = &textRun{start: end}
						value.Reset()
					}
				}
			}
		case xml.CharData:
			if current != nil {
				value.Write(node)
			}
		case xml.EndElement:
			if current != nil {
				current.end, current.text = start, value.String()
				shapeRuns = append(shapeRuns, *current)
				if len(shapeRuns) > 128 {
					return nil
				}
				current = nil
			}
			if inShape && len(stack) == len(shapePath) {
				if isBody {
					bodies++
					bodyRuns = shapeRuns
				} else if includeTextBoxes && !hasPlaceholder {
					textBoxes = append(textBoxes, shapeRuns...)
				}
				inShape = false
			}
			stack = stack[:len(stack)-1]
		case xml.Comment, xml.Directive, xml.ProcInst:
			if current != nil {
				return nil
			}
		}
	}
	if includeTextBoxes {
		return append(bodyRuns, textBoxes...)
	}
	if bodies != 1 {
		return nil
	}
	return bodyRuns
}

func prepareSpeakerNote(slide slidePart, edit SpeakerNotesEdit) (textRun, error) {
	if !slide.notes.editable || edit.Run < 1 || edit.Run > len(slide.notes.runs) || !validText(edit.Text) {
		return textRun{}, fmt.Errorf("지원하는 발표자 노트의 텍스트 범위를 찾을 수 없습니다")
	}
	run := slide.notes.runs[edit.Run-1]
	if run.text != edit.ExpectedText {
		return textRun{}, ErrConflict
	}
	run.text = edit.Text
	return run, nil
}
