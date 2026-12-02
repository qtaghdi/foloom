package pptx

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type MasterTitleFont struct {
	Master int    `json:"master"`
	Family string `json:"family"`
}

type MasterTitleFontChange struct {
	Master   int    `json:"master" jsonschema:"Registered master ID from masterTitleFonts at the current revision"`
	Expected string `json:"expected" jsonschema:"Exact saved Latin title family or theme token returned by get_pptx"`
	Family   string `json:"family" jsonschema:"New literal font family, up to 64 letters, digits, spaces or hyphens"`
}

var masterTitleFontPath = [...]xml.Name{
	{Space: presentationNS, Local: "sldMaster"},
	{Space: presentationNS, Local: "txStyles"},
	{Space: presentationNS, Local: "titleStyle"},
	{Space: drawingNS, Local: "lvl1pPr"},
	{Space: drawingNS, Local: "defRPr"},
	{Space: drawingNS, Local: "latin"},
}

func validTitleFamily(value string) bool {
	return value != "" && strings.TrimSpace(value) == value && utf8.ValidString(value) && utf8.RuneCountInString(value) <= 64 &&
		!strings.ContainsFunc(value, func(ch rune) bool { return !unicode.IsLetter(ch) && !unicode.IsDigit(ch) && ch != ' ' && ch != '-' })
}

func existingTitleFamily(value string) bool {
	return value == "+mj-lt" || value == "+mn-lt" || validTitleFamily(value)
}

// Only the default level-1 Latin title property is eligible. Text in title
// placeholders or layouts may carry their own settings and is left alone.
func readMasterTitleFont(raw []byte) (string, textRun) {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	var stack []xml.Name
	var count [len(masterTitleFontPath)]int
	var span textRun
	var family string
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", textRun{}
		}
		switch node := token.(type) {
		case xml.StartElement:
			stack = append(stack, node.Name)
			depth := len(stack)
			if depth > len(masterTitleFontPath) {
				if slices.Equal(stack[:len(masterTitleFontPath)], masterTitleFontPath[:]) {
					return "", textRun{}
				}
				continue
			}
			if !slices.Equal(stack, masterTitleFontPath[:depth]) {
				continue
			}
			count[depth-1]++
			if depth != len(masterTitleFontPath) {
				continue
			}
			end := int(decoder.InputOffset())
			lo, hi, ok := rawAttributeRange(raw[start:end], "typeface")
			family = unqualifiedAttr(node, "typeface")
			if !ok || !existingTitleFamily(family) {
				return "", textRun{}
			}
			span = textRun{start: start + lo, end: start + hi}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}
	}
	for _, matches := range count {
		if matches != 1 {
			return "", textRun{}
		}
	}
	return family, span
}

func applyMasterTitleFont(data []byte, update MasterTitleFontChange) ([]byte, error) {
	if update.Master < 1 || !existingTitleFamily(update.Expected) || !validTitleFamily(update.Family) {
		return nil, fmt.Errorf("슬라이드 마스터와 제목에 사용할 글꼴 이름을 확인하세요")
	}
	archive, _, metadata, err := readPackage(data)
	if err != nil {
		return nil, err
	}
	if metadata.signed {
		return nil, fmt.Errorf("서명된 PPTX의 마스터는 읽기 전용입니다")
	}
	for _, layout := range metadata.layouts {
		if layout.Master != update.Master || layout.masterTitleFamily == "" {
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
			family, span := readMasterTitleFont(raw)
			if family == "" || family != update.Expected {
				return nil, fmt.Errorf("현재 마스터 제목 글꼴을 다시 확인하세요")
			}
			if family == update.Family {
				return nil, nil
			}
			patch := replaceStructureRange(raw, span.start, span.end, escapedXML(update.Family))
			return writeStructureParts(archive, structureParts{changes: map[string][]byte{part.Name: patch}})
		}
	}
	return nil, fmt.Errorf("등록된 마스터에서 기존 라틴 제목 글꼴을 찾을 수 없습니다")
}
