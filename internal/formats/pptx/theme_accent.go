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

type ThemeAccent struct {
	Theme int    `json:"theme"`
	Slot  string `json:"slot"`
	Color string `json:"color"`
}

type ThemeAccentChange struct {
	Theme    int    `json:"theme" jsonschema:"Registered theme ID from themeAccents on this revision"`
	Slot     string `json:"slot" jsonschema:"Exact direct sRGB slot accent1 through accent6"`
	Expected string `json:"expected" jsonschema:"Current #RRGGBB value for that slot"`
	Color    string `json:"color" jsonschema:"Replacement #RRGGBB value"`
}

var themeAccentSlots = [...]string{"accent1", "accent2", "accent3", "accent4", "accent5", "accent6"}

type themeReference struct{ owner, kind string }

// Theme writes are exposed only when all package relationship records can be
// read within the bound. Presentation-level defaults may share the same
// theme as one master; a second owner makes the operation ineligible.
func themeReferences(parts map[string]*zip.File, overrides map[string]string) map[string][]themeReference {
	references := map[string][]themeReference{}
	var budget uint64 = 8 << 20
	for name, part := range parts {
		if path.Base(path.Dir(name)) != "_rels" || !strings.HasSuffix(name, ".rels") {
			continue
		}
		if part.UncompressedSize64 > budget {
			return nil
		}
		budget -= part.UncompressedSize64
		rels, err := readRelationships(part)
		if err != nil {
			return nil
		}
		base := path.Dir(path.Dir(name))
		owner := path.Join(base, strings.TrimSuffix(path.Base(name), ".rels"))
		for _, rel := range rels {
			if rel.Mode == "External" {
				continue
			}
			target, err := relationshipTarget(base, rel)
			if err != nil {
				return nil
			}
			if overrides["/"+target] == themePartType {
				references[target] = append(references[target], themeReference{owner, rel.Type})
			}
		}
	}
	return references
}

func singleMasterTheme(references []themeReference, main, master string) bool {
	masterCount, mainCount := 0, 0
	for _, use := range references {
		if use.kind != officeRelNS+"/theme" {
			return false
		}
		switch use.owner {
		case master:
			masterCount++
		case main:
			mainCount++
		default:
			return false
		}
	}
	return masterCount == 1 && mainCount <= 1
}

type themeAccentValue struct {
	color string
	span  textRun
}

func readThemeAccents(raw []byte) map[string]themeAccentValue {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	var stack []xml.Name
	var colors map[string]themeAccentValue
	var sections [3]int
	var seen = map[string]int{}
	root := [...]xml.Name{{Space: drawingNS, Local: "theme"}, {Space: drawingNS, Local: "themeElements"}, {Space: drawingNS, Local: "clrScheme"}}
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil
		}
		switch node := token.(type) {
		case xml.StartElement:
			stack = append(stack, node.Name)
			depth := len(stack)
			if depth <= len(root) && slices.Equal(stack, root[:depth]) {
				sections[depth-1]++
				continue
			}
			if depth <= len(root) || !slices.Equal(stack[:3], root[:]) || stack[3].Space != drawingNS ||
				!slices.Contains(themeAccentSlots[:], stack[3].Local) {
				continue
			}
			key := stack[3].Local
			switch {
			case depth == 4:
				seen[key]++
			case depth == 5 && node.Name == (xml.Name{Space: drawingNS, Local: "srgbClr"}) && colors[key].span.start == 0:
				end := int(decoder.InputOffset())
				lo, hi, ok := rawAttributeRange(raw[start:end], "val")
				if !ok || !knownPreviewAttributes(node, func(name, value string) bool { return name == "val" && previewRGB(value) != "" }) {
					seen[key]++
					continue
				}
				if colors == nil {
					colors = map[string]themeAccentValue{}
				}
				span := textRun{start: start + lo, end: start + hi}
				colors[key] = themeAccentValue{previewRGB(string(raw[span.start:span.end])), span}
			default:
				// A color modifier or an alternate color source must stay intact.
				seen[key]++
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}
	}
	if sections != [3]int{1, 1, 1} {
		return nil
	}
	for name, value := range colors {
		if seen[name] != 1 || value.color == "" {
			delete(colors, name)
		}
	}
	return colors
}

func applyThemeAccent(data []byte, update ThemeAccentChange) ([]byte, error) {
	expected, next := previewHexColor(update.Expected), previewHexColor(update.Color)
	if update.Theme < 1 || !slices.Contains(themeAccentSlots[:], update.Slot) || expected == "" || next == "" {
		return nil, fmt.Errorf("테마, 강조색 번호와 여섯 자리 RGB 색상을 확인하세요")
	}
	archive, _, metadata, err := readPackage(data)
	if err != nil {
		return nil, err
	}
	if metadata.signed {
		return nil, fmt.Errorf("서명된 PPTX의 테마는 읽기 전용입니다")
	}
	for _, layout := range metadata.layouts {
		if layout.Master != update.Theme || layout.themeAccents[update.Slot].color == "" {
			continue
		}
		for _, part := range archive.File {
			if part.Name != layout.themePart {
				continue
			}
			raw, err := readPart(part, 2<<20)
			if err != nil {
				return nil, err
			}
			current := readThemeAccents(raw)[update.Slot]
			if current.color == "" || current.color != expected {
				return nil, fmt.Errorf("현재 테마 강조색을 다시 확인하세요")
			}
			if current.color == next {
				return nil, nil
			}
			patch := replaceStructureRange(raw, current.span.start, current.span.end, next[1:])
			return writeStructureParts(archive, structureParts{changes: map[string][]byte{part.Name: patch}})
		}
	}
	return nil, fmt.Errorf("다른 마스터나 구성 파일과 공유되지 않는 테마의 직접 RGB 강조색만 바꿀 수 있습니다")
}
