package pptx

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"slices"
)

type MasterBackground struct {
	Master int    `json:"master"`
	Color  string `json:"color"`
}

type MasterBackgroundChange struct {
	Master   int    `json:"master" jsonschema:"Registered master ID with an editable background in this revision"`
	Expected string `json:"expected" jsonschema:"Current six-digit master background in #RRGGBB form"`
	Color    string `json:"color" jsonschema:"Replacement six-digit sRGB background in #RRGGBB form"`
}

var masterBackgroundPath = [...]xml.Name{
	{Space: presentationNS, Local: "sldMaster"},
	{Space: presentationNS, Local: "cSld"},
	{Space: presentationNS, Local: "bg"},
	{Space: presentationNS, Local: "bgPr"},
	{Space: drawingNS, Local: "solidFill"},
	{Space: drawingNS, Local: "srgbClr"},
}

// Read only the directly defined master color. Any additional background
// source or effect makes the operation ineligible for an isolated edit.
func masterBackgroundValue(raw []byte) (string, textRun) {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	var stack []xml.Name
	var count [len(masterBackgroundPath)]int
	var span textRun
	var color string
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", textRun{}
		}
		switch element := token.(type) {
		case xml.StartElement:
			stack = append(stack, element.Name)
			depth := len(stack)
			if depth <= len(masterBackgroundPath) && slices.Equal(stack, masterBackgroundPath[:depth]) {
				count[depth-1]++
				if depth >= 3 && !knownMasterBackgroundAttributes(element) {
					return "", textRun{}
				}
				if depth != len(masterBackgroundPath) {
					continue
				}
				end := int(decoder.InputOffset())
				lo, hi, ok := rawAttributeRange(raw[start:end], "val")
				if !ok {
					return "", textRun{}
				}
				span = textRun{start: start + lo, end: start + hi}
				color = previewRGB(string(raw[span.start:span.end]))
				continue
			}
			if depth <= 3 || !slices.Equal(stack[:3], masterBackgroundPath[:3]) {
				continue
			}
			if depth != 5 || stack[3] != masterBackgroundPath[3] || element.Name != (xml.Name{Space: drawingNS, Local: "effectLst"}) ||
				!knownMasterBackgroundAttributes(element) {
				return "", textRun{}
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}
	}
	for _, matches := range count {
		if matches != 1 {
			return "", textRun{}
		}
	}
	return color, span
}

func knownMasterBackgroundAttributes(element xml.StartElement) bool {
	return knownPreviewAttributes(element, func(name, value string) bool {
		switch element.Name.Local {
		case "bg":
			return name == "bwMode" && value == "auto"
		case "bgPr":
			return name == "shadeToTitle" && (value == "0" || value == "false")
		case "srgbClr":
			return name == "val" && previewRGB(value) != ""
		default:
			return false
		}
	})
}

func applyMasterBackground(data []byte, update MasterBackgroundChange) ([]byte, error) {
	expected, color := previewHexColor(update.Expected), previewHexColor(update.Color)
	if update.Master < 1 || expected == "" || color == "" {
		return nil, fmt.Errorf("슬라이드 마스터와 여섯 자리 RGB 배경색을 확인하세요")
	}
	archive, _, metadata, err := readPackage(data)
	if err != nil {
		return nil, err
	}
	if metadata.signed {
		return nil, fmt.Errorf("서명된 PPTX의 마스터는 읽기 전용입니다")
	}
	for _, layout := range metadata.layouts {
		if layout.Master != update.Master || layout.masterColor == "" {
			continue
		}
		for _, part := range archive.File {
			if part.Name != layout.masterPart {
				continue
			}
			raw, err := readPart(part, 2<<20)
			if err != nil {
				return nil, err
			}
			current, span := masterBackgroundValue(raw)
			if current == "" || current != expected {
				return nil, fmt.Errorf("현재 마스터 배경색을 다시 확인하세요")
			}
			if current == color {
				return nil, nil
			}
			patch := replaceStructureRange(raw, span.start, span.end, color[1:])
			return writeStructureParts(archive, structureParts{changes: map[string][]byte{part.Name: patch}})
		}
	}
	return nil, fmt.Errorf("직접 지정된 단색 마스터 배경만 변경할 수 있습니다")
}

func previewHexColor(value string) string {
	if len(value) != 7 || value[0] != '#' {
		return ""
	}
	return previewRGB(value[1:])
}
