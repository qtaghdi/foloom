package pptx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"path"
	"slices"
	"strings"
)

const slideLayoutPartType = "application/vnd.openxmlformats-officedocument.presentationml.slideLayout+xml"
const slideMasterPartType = "application/vnd.openxmlformats-officedocument.presentationml.slideMaster+xml"

type SlideLayout struct {
	ID     int    `json:"id"`
	Name   string `json:"name,omitempty"`
	Type   string `json:"type,omitempty"`
	Master int    `json:"master"`
}

type registeredLayout struct {
	SlideLayout
	part              string
	background        flatBackground
	colors            map[string]string
	masterPart        string
	masterColor       string
	masterTitleFamily string
	masterTexts       []masterTextRecord
	themePart         string
	themeAccents      map[string]themeAccentValue
	placeholders      []slidePlaceholder
}

type layoutRef struct {
	Relationship string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
}

// Catalog entries must be listed by a registered master and have an unambiguous
// reciprocal internal relationship. A malformed or very large catalog must
// not block opening or ordinary text editing for existing slides.
func loadRegisteredLayouts(parts map[string]*zip.File, main string) []registeredLayout {
	var budget uint64 = 16 << 20
	read := func(name string, value any) []byte {
		part := parts[name]
		if part == nil || part.UncompressedSize64 > budget {
			return nil
		}
		budget -= part.UncompressedSize64
		raw, err := readPart(part, 2<<20)
		if err != nil || xml.Unmarshal(raw, value) != nil {
			return nil
		}
		return raw
	}
	readRels := func(name string) ([]relationship, error) {
		part := parts[name]
		if part == nil || part.UncompressedSize64 > budget {
			return readRelationships(nil)
		}
		budget -= part.UncompressedSize64
		return readRelationships(part)
	}
	var catalog struct {
		XMLName xml.Name    `xml:"http://schemas.openxmlformats.org/presentationml/2006/main presentation"`
		Masters []layoutRef `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldMasterIdLst>sldMasterId"`
	}
	if read(main, &catalog) == nil || len(catalog.Masters) > 24 {
		return nil
	}
	var types struct {
		XMLName   xml.Name `xml:"http://schemas.openxmlformats.org/package/2006/content-types Types"`
		Overrides []struct {
			Name string `xml:"PartName,attr"`
			Type string `xml:"ContentType,attr"`
		} `xml:"http://schemas.openxmlformats.org/package/2006/content-types Override"`
	}
	if read(contentTypeFile, &types) == nil {
		return nil
	}
	overrides := make(map[string]string, len(types.Overrides))
	for _, item := range types.Overrides {
		if _, exists := overrides[item.Name]; exists {
			overrides[item.Name] = ""
		} else {
			overrides[item.Name] = item.Type
		}
	}
	mainRels, err := readRels(partRelationshipsName(main))
	if err != nil {
		return nil
	}
	resolve := func(source, id, kind string, rels []relationship) string {
		for _, rel := range rels {
			if id != "" && rel.ID == id && rel.Type == officeRelNS+"/"+kind {
				target, _ := relationshipTarget(path.Dir(source), rel)
				return target
			}
		}
		return ""
	}
	seen := make(map[string]bool)
	var layouts []registeredLayout
	themes := make(map[string]previewTheme)
	accentValues := make(map[string]map[string]themeAccentValue)
	var themeOwners map[string][]themeReference
	var scannedThemeOwners bool
	var themeBudget uint64 = 8 << 20
	readTheme := func(part *zip.File) previewTheme {
		var theme previewTheme
		if part == nil || part.UncompressedSize64 > themeBudget {
			return theme
		}
		themeBudget -= part.UncompressedSize64
		raw, err := readPart(part, 2<<20)
		if err != nil || xml.Unmarshal(raw, &theme) != nil {
			return previewTheme{}
		}
		accentValues[part.Name] = readThemeAccents(raw)
		return theme
	}
	attempts := 0
	for masterIndex, entry := range catalog.Masters {
		master := resolve(main, entry.Relationship, "slideMaster", mainRels)
		if master == "" || overrides["/"+master] != slideMasterPartType || seen[master] {
			continue
		}
		seen[master] = true
		var contents struct {
			XMLName   xml.Name          `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldMaster"`
			Layouts   []layoutRef       `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldLayoutIdLst>sldLayoutId"`
			Canvas    []previewCanvas   `xml:"http://schemas.openxmlformats.org/presentationml/2006/main cSld"`
			ColorMaps []previewColorMap `xml:"http://schemas.openxmlformats.org/presentationml/2006/main clrMap"`
		}
		masterXML := read(master, &contents)
		if masterXML == nil {
			continue
		}
		masterColor, _ := masterBackgroundValue(masterXML)
		masterTitleFamily, _ := readMasterTitleFont(masterXML)
		masterTexts := readMasterTexts(masterXML, masterIndex+1)
		masterRels, err := readRels(partRelationshipsName(master))
		if err != nil {
			continue
		}
		var colors map[string]string
		var editableAccents map[string]themeAccentValue
		themePath, themeErr := uniqueStructureTarget(path.Dir(master), masterRels, "theme")
		if themeErr == nil && overrides["/"+themePath] == themePartType {
			theme, cached := themes[themePath]
			if !cached {
				theme = readTheme(parts[themePath])
				themes[themePath] = theme
			}
			colors = theme.mappedColors(contents.ColorMaps)
			if len(accentValues[themePath]) != 0 {
				if !scannedThemeOwners {
					themeOwners = themeReferences(parts, overrides)
					scannedThemeOwners = true
				}
				if singleMasterTheme(themeOwners[themePath], main, master) {
					editableAccents = accentValues[themePath]
				}
			}
		}
		for _, link := range contents.Layouts {
			attempts++
			if attempts > 128 {
				return layouts
			}
			target := resolve(master, link.Relationship, "slideLayout", masterRels)
			if target == "" || overrides["/"+target] != slideLayoutPartType || seen[target] {
				continue
			}
			var layout struct {
				XMLName           xml.Name                  `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldLayout"`
				Type              string                    `xml:"type,attr"`
				Canvas            []previewCanvas           `xml:"http://schemas.openxmlformats.org/presentationml/2006/main cSld"`
				ColorMapOverrides []previewColorMapOverride `xml:"http://schemas.openxmlformats.org/presentationml/2006/main clrMapOvr"`
			}
			layoutXML := read(target, &layout)
			if layoutXML == nil {
				continue
			}
			relations, err := readRels(partRelationshipsName(target))
			if err != nil {
				continue
			}
			owner, err := uniqueStructureTarget(path.Dir(target), relations, "slideMaster")
			if err != nil || owner != master {
				continue
			}
			seen[target] = true
			var name string
			if len(layout.Canvas) == 1 {
				name = strings.TrimSpace(layout.Canvas[0].Name)
			}
			kind := strings.TrimSpace(layout.Type)
			if len(name) > 192 || !validText(name) {
				name = ""
			}
			if len(kind) > 48 || !validText(kind) {
				kind = ""
			}
			background := previewBackground(layout.Canvas)
			if !background.defined {
				background = previewBackground(contents.Canvas)
			}
			layoutColors := colors
			if !usesMasterColors(layout.ColorMapOverrides) {
				layoutColors = nil
			}
			placeholders, placeholdersOK := readSlidePlaceholders(layoutXML, "sldLayout")
			if !placeholdersOK {
				placeholders = nil
			}
			layouts = append(layouts, registeredLayout{SlideLayout: SlideLayout{
				ID: len(layouts) + 1, Name: name, Type: kind, Master: masterIndex + 1,
			}, part: target, background: background, colors: layoutColors, masterPart: master, masterColor: masterColor, masterTitleFamily: masterTitleFamily, masterTexts: masterTexts, themePart: themePath, themeAccents: editableAccents, placeholders: placeholders})
		}
	}
	return layouts
}

type SlideLayoutChange struct {
	Slide    int `json:"slide" jsonschema:"1-based slide number from the current revision"`
	Expected int `json:"expected" jsonschema:"Expected current layout ID on that slide"`
	Layout   int `json:"layout" jsonschema:"ID of the new layout from the same master"`
}

func readSlideLayout(parts map[string]*zip.File, layouts []registeredLayout, slide *slidePart, budget *uint64, editable bool, background flatBackground, placeholders []slidePlaceholder) {
	part := parts[partRelationshipsName(slide.name)]
	if part == nil || part.UncompressedSize64 > *budget {
		return
	}
	*budget -= part.UncompressedSize64
	rels, err := readRelationships(part)
	if err != nil {
		return
	}
	target, err := uniqueStructureTarget(path.Dir(slide.name), rels, "slideLayout")
	if err != nil {
		return
	}
	for _, layout := range layouts {
		if layout.part != target {
			continue
		}
		selected := background
		if !background.defined {
			selected = layout.background
		}
		slide.background = selected.color
		if slide.background == "" && background.masterMapping {
			slide.background = layout.colors[selected.scheme]
		}
		if !editable || !matchesSlidePlaceholders(layout, placeholders) {
			return
		}
		slide.layoutID = layout.ID
		for _, next := range layouts {
			if next.Master == layout.Master && next.ID != layout.ID && matchesSlidePlaceholders(next, placeholders) {
				slide.compatibleLayouts = append(slide.compatibleLayouts, next.ID)
			}
		}
		slide.canChangeLayout = len(slide.compatibleLayouts) > 0
		return
	}
}

func slideLayoutCandidate(data []byte, change SlideLayoutChange) ([]byte, error) {
	archive, slides, metadata, err := readPackage(data)
	if err != nil {
		return nil, err
	}
	if metadata.signed || change.Slide < 1 || change.Slide > len(slides) || change.Expected < 1 ||
		change.Layout < 1 || change.Layout > len(metadata.layouts) {
		return nil, fmt.Errorf("레이아웃을 변경할 수 있는 슬라이드 및 레이아웃을 선택하세요")
	}
	slide := slides[change.Slide-1]
	if !slide.canChangeLayout || slide.layoutID != change.Expected {
		return nil, fmt.Errorf("현재 슬라이드 레이아웃을 다시 확인하세요")
	}
	if change.Layout == slide.layoutID {
		return nil, nil
	}
	next := metadata.layouts[change.Layout-1]
	if !slices.Contains(slide.compatibleLayouts, next.ID) {
		return nil, fmt.Errorf("현재 자리 표시자와 호환되는 같은 마스터의 레이아웃을 선택하세요")
	}
	relsName := partRelationshipsName(slide.name)
	parts := make(map[string]*zip.File, len(archive.File))
	for _, part := range archive.File {
		parts[part.Name] = part
	}
	if err := validateStructureRoot(parts[next.part], "sldLayout"); err != nil {
		return nil, err
	}
	rels, err := readPart(parts[relsName], 1<<20)
	if err != nil {
		return nil, err
	}
	updated, err := changeSlideLayoutTarget(rels, next.part)
	if err != nil {
		return nil, err
	}
	return writeStructureParts(archive, structureParts{changes: map[string][]byte{relsName: updated}})
}

func changeSlideLayoutTarget(xmlBytes []byte, target string) ([]byte, error) {
	matches, _, err := locateStructureChildren(xmlBytes, xml.Name{Space: packageRelNS, Local: "Relationships"},
		func(item xml.StartElement) bool {
			return item.Name == (xml.Name{Space: packageRelNS, Local: "Relationship"}) && unqualifiedAttr(item, "Type") == officeRelNS+"/slideLayout"
		})
	if err != nil || len(matches) != 1 {
		return nil, fmt.Errorf("슬라이드 레이아웃 관계를 확인할 수 없습니다")
	}
	current := matches[0]
	start, end, ok := rawAttributeRange(xmlBytes[current.start:current.end], "Target")
	if !ok {
		return nil, fmt.Errorf("슬라이드 레이아웃 관계 대상을 확인할 수 없습니다")
	}
	return replaceStructureRange(xmlBytes, current.start+start, current.start+end, escapedXML("/"+target)), nil
}

// Locate a plain attribute in an already decoded opening tag without
// re-encoding the surrounding formatting or namespaces.
func rawAttributeRange(opening []byte, target string) (int, int, bool) {
	offset := 1
	for offset < len(opening) && !attributeDelimiter(opening[offset]) {
		offset++
	}
	start, end := 0, 0
	for offset < len(opening) {
		offset = skipXMLSpace(opening, offset)
		if offset == len(opening) || opening[offset] == '/' || opening[offset] == '>' {
			break
		}
		nameStart := offset
		for offset < len(opening) && !attributeDelimiter(opening[offset]) {
			offset++
		}
		name := string(opening[nameStart:offset])
		offset = skipXMLSpace(opening, offset)
		if offset == len(opening) || opening[offset] != '=' {
			return 0, 0, false
		}
		offset = skipXMLSpace(opening, offset+1)
		if offset == len(opening) || opening[offset] != '\'' && opening[offset] != '"' {
			return 0, 0, false
		}
		valueStart := offset + 1
		valueLen := bytes.IndexByte(opening[valueStart:], opening[offset])
		if valueLen < 0 {
			return 0, 0, false
		}
		valueEnd := valueStart + valueLen
		if name == target {
			if start != 0 {
				return 0, 0, false
			}
			start, end = valueStart, valueEnd
		}
		offset = valueEnd + 1
	}
	return start, end, start > 0 && start < end
}
