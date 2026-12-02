package pptx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
)

const (
	contentTypeNS   = "http://schemas.openxmlformats.org/package/2006/content-types"
	packageRelNS    = "http://schemas.openxmlformats.org/package/2006/relationships"
	slidePartType   = "application/vnd.openxmlformats-officedocument.presentationml.slide+xml"
	contentTypeFile = "[Content_Types].xml"
	extendedPropsNS = "http://schemas.openxmlformats.org/officeDocument/2006/extended-properties"
)

// SlideStructureEdit appends one slide or deletes one existing 1-based position.
type SlideStructureEdit struct {
	Append           bool                    `json:"append,omitempty"`
	Delete           int                     `json:"delete,omitempty"`
	Layout           int                     `json:"layout,omitempty" jsonschema:"Optional layout ID from the existing document revision when appending"`
	ThemeAccent      *ThemeAccentChange      `json:"themeAccent,omitempty" jsonschema:"Change a direct accent color for an exclusively registered theme"`
	MasterText       *MasterTextChange       `json:"masterText,omitempty" jsonschema:"Change a registered master common text box run"`
	MasterTitleFont  *MasterTitleFontChange  `json:"masterTitleFont,omitempty" jsonschema:"Change a registered master default Latin title family"`
	MasterBackground *MasterBackgroundChange `json:"masterBackground,omitempty" jsonschema:"Change an eligible slide master background shared by its inheriting slides"`
	ChangeLayout     *SlideLayoutChange      `json:"changeLayout,omitempty" jsonschema:"Apply another registered layout from the same master to a supported slide"`
}

type slideStructure struct {
	archive       *zip.Reader
	parts         map[string]*zip.File
	slides        []slidePart
	layouts       []registeredLayout
	main          string
	mainRels      string
	properties    string
	presentation  []byte
	relationships []byte
	contentTypes  []byte
	slideIDs      []textRun
	identities    []structureIdentity
	rels          []relationship
	referencedBy  map[string][]structureReference
}

type structureParts struct {
	changes map[string][]byte
	removed map[string]bool
	added   []structurePart
}

type structurePart struct {
	name    string
	content []byte
}

type structureIdentity struct {
	ID       uint64
	Relation string
}

func (identity *structureIdentity) UnmarshalXML(decoder *xml.Decoder, item xml.StartElement) error {
	id, relation, ok := slideIdentifiers(item)
	if !ok {
		return fmt.Errorf("PPTX 슬라이드 ID를 확인할 수 없습니다")
	}
	identity.ID, identity.Relation = id, relation
	return decoder.Skip()
}

type structureReference struct {
	part, id, kind string
}

func slideStructureCandidate(data []byte, edit SlideStructureEdit) ([]byte, error) {
	if edit.MasterText != nil {
		if edit.Append || edit.Delete != 0 || edit.Layout != 0 || edit.ChangeLayout != nil || edit.MasterBackground != nil ||
			edit.ThemeAccent != nil || edit.MasterTitleFont != nil {
			return nil, fmt.Errorf("마스터 공통 텍스트 변경을 독립적으로 지정하세요")
		}
		return applyMasterText(data, *edit.MasterText)
	}
	if edit.MasterTitleFont != nil {
		if edit.Append || edit.Delete != 0 || edit.Layout != 0 || edit.ChangeLayout != nil || edit.MasterBackground != nil || edit.ThemeAccent != nil {
			return nil, fmt.Errorf("마스터 제목 글꼴 변경을 독립적으로 지정하세요")
		}
		return applyMasterTitleFont(data, *edit.MasterTitleFont)
	}
	if edit.ThemeAccent != nil {
		if edit.Append || edit.Delete != 0 || edit.Layout != 0 || edit.ChangeLayout != nil || edit.MasterBackground != nil {
			return nil, fmt.Errorf("테마 강조색 변경을 독립적으로 지정하세요")
		}
		return applyThemeAccent(data, *edit.ThemeAccent)
	}
	if edit.MasterBackground != nil {
		if edit.Append || edit.Delete != 0 || edit.Layout != 0 || edit.ChangeLayout != nil {
			return nil, fmt.Errorf("마스터 배경 변경을 독립적으로 지정하세요")
		}
		return applyMasterBackground(data, *edit.MasterBackground)
	}
	if edit.ChangeLayout != nil {
		if edit.Append || edit.Delete != 0 || edit.Layout != 0 {
			return nil, fmt.Errorf("레이아웃 변경을 독립적으로 지정하세요")
		}
		return slideLayoutCandidate(data, *edit.ChangeLayout)
	}

	if edit.Append == (edit.Delete != 0) || edit.Delete < 0 || edit.Layout < 0 || (!edit.Append && edit.Layout != 0) {
		return nil, fmt.Errorf("슬라이드 한 장 추가 또는 삭제를 지정하세요")
	}
	structure, err := openSlideStructure(data)
	if err != nil {
		return nil, err
	}
	var plan structureParts
	count := len(structure.slides)
	if edit.Append {
		plan, err = structure.planAppend(edit.Layout)
		count++
	} else {
		plan, err = structure.planDelete(edit.Delete)
		count--
	}
	if err != nil {
		return nil, err
	}
	if err := structure.updateSlideCount(plan.changes, count); err != nil {
		return nil, err
	}
	candidate, err := writeStructureParts(structure.archive, plan)
	if err != nil {
		return nil, err
	}
	if _, _, _, err := readPackage(candidate); err != nil {
		return nil, err
	}
	return candidate, nil
}

func openSlideStructure(data []byte) (*slideStructure, error) {
	archive, slides, metadata, err := readPackage(data)
	if err != nil {
		return nil, err
	}
	if metadata.signed || len(slides) == 0 {
		return nil, fmt.Errorf("서명되었거나 슬라이드가 없는 PPTX의 구성을 변경할 수 없습니다")
	}
	parts := make(map[string]*zip.File, len(archive.File))
	for _, file := range archive.File {
		parts[file.Name] = file
	}
	rootRels, err := readRelationships(parts["_rels/.rels"])
	if err != nil {
		return nil, err
	}
	main, err := presentationPart(parts, rootRels)
	if err != nil {
		return nil, err
	}
	var properties string
	for _, rel := range rootRels {
		if rel.Type != officeRelNS+"/extended-properties" {
			continue
		}
		if properties != "" {
			return nil, fmt.Errorf("PPTX 문서 속성 관계가 여러 개입니다")
		}
		properties, err = relationshipTarget("", rel)
		if err != nil {
			return nil, err
		}
	}
	presentation, err := readPart(parts[main], 2<<20)
	if err != nil {
		return nil, err
	}
	spans, restricted, err := slideListSpans(presentation)
	if err != nil {
		return nil, err
	}
	if len(spans) != len(slides) || restricted {
		return nil, fmt.Errorf("구역이나 사용자 지정 쇼가 있는 PPTX의 구성을 변경할 수 없습니다")
	}
	ranged, err := presentationShowHasRange(parts, main)
	if err != nil {
		return nil, err
	}
	if ranged {
		return nil, fmt.Errorf("재생 범위가 지정된 PPTX의 구성을 변경할 수 없습니다")
	}
	mainRels := partRelationshipsName(main)
	rels, err := readRelationships(parts[mainRels])
	if err != nil {
		return nil, err
	}
	relationships, err := readPart(parts[mainRels], 1<<20)
	if err != nil {
		return nil, err
	}
	contentTypes, err := readPart(parts[contentTypeFile], 1<<20)
	if err != nil {
		return nil, err
	}
	var deck struct {
		Lists []struct {
			Identities []structureIdentity `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldId"`
		} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldIdLst"`
	}
	if err := xml.Unmarshal(presentation, &deck); err != nil {
		return nil, err
	}
	if len(deck.Lists) != 1 || len(deck.Lists[0].Identities) != len(spans) {
		return nil, fmt.Errorf("PPTX 슬라이드 ID를 확인할 수 없습니다")
	}
	references, err := structureReferences(parts)
	if err != nil {
		return nil, err
	}
	return &slideStructure{archive: archive, parts: parts, slides: slides, layouts: metadata.layouts, main: main, mainRels: mainRels,
		properties: properties, presentation: presentation, relationships: relationships, contentTypes: contentTypes, slideIDs: spans,
		identities: deck.Lists[0].Identities, rels: rels, referencedBy: references}, nil
}

func (s *slideStructure) updateSlideCount(changes map[string][]byte, count int) error {
	if s.properties == "" {
		return nil
	}
	data, err := readPart(s.parts[s.properties], 1<<20)
	if err != nil {
		return err
	}
	fields, _, err := locateStructureChildren(data, xml.Name{Space: extendedPropsNS, Local: "Properties"}, func(element xml.StartElement) bool {
		return element.Name == (xml.Name{Space: extendedPropsNS, Local: "Slides"})
	})
	if err != nil {
		return err
	}
	if len(fields) > 1 {
		return fmt.Errorf("PPTX 문서 속성에 슬라이드 수가 여러 번 지정되었습니다")
	}
	if len(fields) == 1 {
		field := fields[0]
		replacement := fmt.Sprintf(`<Slides xmlns="%s">%d</Slides>`, extendedPropsNS, count)
		changes[s.properties] = replaceStructureRange(data, field.start, field.end, replacement)
	}
	return nil
}

func partRelationshipsName(name string) string {
	return path.Join(path.Dir(name), "_rels", path.Base(name)+".rels")
}

func (s *slideStructure) planAppend(choice int) (structureParts, error) {
	if len(s.slides) >= 300 {
		return structureParts{}, fmt.Errorf("PPTX 슬라이드 개수 한도에 도달했습니다")
	}
	var layout string
	var placeholders []slidePlaceholder
	if choice > 0 {
		if choice > len(s.layouts) {
			return structureParts{}, fmt.Errorf("현재 프레젠테이션의 레이아웃을 선택하세요")
		}
		selected := s.layouts[choice-1]
		layout, placeholders = selected.part, selected.placeholders
		if err := validateStructureRoot(s.parts[layout], "sldLayout"); err != nil {
			return structureParts{}, err
		}
	} else {
		last := s.slides[len(s.slides)-1].name
		var err error
		layout, err = s.reusableLayout(last, false)
		if err != nil {
			return structureParts{}, err
		}
	}
	partName, relID, err := s.availableSlideIdentity()
	if err != nil {
		return structureParts{}, err
	}
	uid, err := s.nextSlideID()
	if err != nil {
		return structureParts{}, err
	}
	body, err := starterSlideXML(s.presentation)
	if err != nil {
		return structureParts{}, err
	}
	if len(placeholders) > 0 {
		body = slideWithNativePlaceholders(placeholders)
	}
	presentationAt := s.slideIDs[len(s.slideIDs)-1].end
	relElement := fmt.Sprintf(`<Relationship xmlns="%s" Id="%s" Type="%s/slide" Target="%s"/>`,
		packageRelNS, relID, officeRelNS, escapedXML("/"+partName))
	_, relEnd, err := locateStructureChildren(s.relationships, xml.Name{Space: packageRelNS, Local: "Relationships"}, nil)
	if err != nil {
		return structureParts{}, err
	}
	_, ctEnd, err := locateStructureChildren(s.contentTypes, xml.Name{Space: contentTypeNS, Local: "Types"}, nil)
	if err != nil {
		return structureParts{}, err
	}
	newSlideID := fmt.Sprintf(`<p:sldId xmlns:p="%s" xmlns:r="%s" id="%d" r:id="%s"/>`, presentationNS, officeRelNS, uid, relID)
	typeElement := fmt.Sprintf(`<Override xmlns="%s" PartName="%s" ContentType="%s"/>`, contentTypeNS, escapedXML("/"+partName), slidePartType)
	plan := structureParts{changes: map[string][]byte{
		s.main:          replaceStructureRange(s.presentation, presentationAt, presentationAt, newSlideID),
		s.mainRels:      replaceStructureRange(s.relationships, relEnd, relEnd, relElement),
		contentTypeFile: replaceStructureRange(s.contentTypes, ctEnd, ctEnd, typeElement),
	}}
	plan.added = []structurePart{
		{partName, []byte(body)},
		{partRelationshipsName(partName), []byte(fmt.Sprintf(`<Relationships xmlns="%s"><Relationship Id="rId1" Type="%s/slideLayout" Target="%s"/></Relationships>`,
			packageRelNS, officeRelNS, escapedXML("/"+layout)))},
	}
	return plan, nil
}

func (s *slideStructure) planDelete(position int) (structureParts, error) {
	if len(s.slides) == 1 || position > len(s.slides) {
		return structureParts{}, fmt.Errorf("마지막 슬라이드는 삭제할 수 없으며 현재 슬라이드 번호를 지정해야 합니다")
	}
	name := s.slides[position-1].name
	if _, err := s.reusableLayout(name, true); err != nil {
		return structureParts{}, err
	}
	span := s.slideIDs[position-1]
	relID := s.identities[position-1].Relation
	for _, ref := range s.referencedBy[strings.ToLower(name)] {
		if ref.part != s.mainRels || ref.id != relID || ref.kind != officeRelNS+"/slide" {
			return structureParts{}, fmt.Errorf("다른 슬라이드나 구성 파일이 이 슬라이드를 참조하고 있습니다")
		}
	}
	rels, _, err := locateStructureChildren(s.relationships, xml.Name{Space: packageRelNS, Local: "Relationships"}, func(element xml.StartElement) bool {
		return element.Name == (xml.Name{Space: packageRelNS, Local: "Relationship"}) && unqualifiedAttr(element, "Id") == relID
	})
	if err != nil {
		return structureParts{}, err
	}
	var correctType bool
	types, _, err := locateStructureChildren(s.contentTypes, xml.Name{Space: contentTypeNS, Local: "Types"}, func(element xml.StartElement) bool {
		if element.Name == (xml.Name{Space: contentTypeNS, Local: "Override"}) &&
			strings.EqualFold(unqualifiedAttr(element, "PartName"), "/"+name) {
			correctType = unqualifiedAttr(element, "ContentType") == slidePartType
			return true
		}
		return false
	})
	if err != nil {
		return structureParts{}, err
	}
	if len(rels) != 1 || len(types) != 1 || !correctType {
		return structureParts{}, fmt.Errorf("삭제할 슬라이드의 관계 또는 구성 유형을 확인할 수 없습니다")
	}
	return structureParts{
		changes: map[string][]byte{
			s.main:          replaceStructureRange(s.presentation, span.start, span.end, ""),
			s.mainRels:      replaceStructureRange(s.relationships, rels[0].start, rels[0].end, ""),
			contentTypeFile: replaceStructureRange(s.contentTypes, types[0].start, types[0].end, ""),
		},
		removed: map[string]bool{name: true, partRelationshipsName(name): true},
	}, nil
}

func (s *slideStructure) availableSlideIdentity() (string, string, error) {
	names := make(map[string]bool, len(s.parts))
	for name := range s.parts {
		names[strings.ToLower(name)] = true
	}
	for target := range s.referencedBy {
		names[target] = true
	}
	_, _, err := locateStructureChildren(s.contentTypes, xml.Name{Space: contentTypeNS, Local: "Types"}, func(element xml.StartElement) bool {
		if element.Name == (xml.Name{Space: contentTypeNS, Local: "Override"}) {
			names[strings.ToLower(strings.TrimPrefix(unqualifiedAttr(element, "PartName"), "/"))] = true
		}
		return false
	})
	if err != nil {
		return "", "", err
	}
	ids := make(map[string]bool, len(s.rels))
	for _, relationship := range s.rels {
		ids[relationship.ID] = true
	}
	for index := 1; index <= 8000; index++ {
		id := "rIdFoloomSlide" + strconv.Itoa(index)
		name := path.Join(path.Dir(s.main), "slides", "slide"+strconv.Itoa(index)+".xml")
		if !ids[id] && !names[strings.ToLower(name)] && !names[strings.ToLower(partRelationshipsName(name))] {
			return name, id, nil
		}
	}
	return "", "", fmt.Errorf("새 PPTX 슬라이드 경로를 선택할 수 없습니다")
}

func (s *slideStructure) nextSlideID() (uint64, error) {
	var largest uint64 = 255
	for _, identity := range s.identities {
		largest = max(largest, identity.ID)
	}
	if largest >= math.MaxInt32 {
		return 0, fmt.Errorf("새 PPTX 슬라이드 ID를 할당할 수 없습니다")
	}
	return largest + 1, nil
}

// Validate the layout and master graph through its package relationships.
func (s *slideStructure) reusableLayout(slide string, onlyLayout bool) (string, error) {
	rels, err := readRelationships(s.parts[partRelationshipsName(slide)])
	if err != nil {
		return "", err
	}
	if onlyLayout && len(rels) != 1 {
		return "", fmt.Errorf("다른 개체를 연결하는 슬라이드는 삭제할 수 없습니다")
	}
	layout, err := uniqueStructureTarget(path.Dir(slide), rels, "slideLayout")
	if err != nil {
		return "", err
	}
	if err := validateStructureRoot(s.parts[layout], "sldLayout"); err != nil {
		return "", err
	}
	layoutRels, err := readRelationships(s.parts[partRelationshipsName(layout)])
	if err != nil {
		return "", err
	}
	master, err := uniqueStructureTarget(path.Dir(layout), layoutRels, "slideMaster")
	if err != nil {
		return "", err
	}
	if err := validateStructureRoot(s.parts[master], "sldMaster"); err != nil {
		return "", err
	}
	for _, rel := range s.rels {
		if rel.Type == officeRelNS+"/slideMaster" {
			target, err := relationshipTarget(path.Dir(s.main), rel)
			if err == nil && target == master {
				return layout, nil
			}
		}
	}
	return "", fmt.Errorf("프레젠테이션에 등록된 슬라이드 마스터를 찾을 수 없습니다")
}

func uniqueStructureTarget(base string, rels []relationship, kind string) (string, error) {
	var found string
	for _, rel := range rels {
		if rel.Type != officeRelNS+"/"+kind {
			continue
		}
		if found != "" {
			return "", fmt.Errorf("슬라이드 레이아웃 또는 마스터 관계가 여러 개입니다")
		}
		target, err := relationshipTarget(base, rel)
		if err != nil {
			return "", err
		}
		found = target
	}
	if found == "" {
		return "", fmt.Errorf("슬라이드 레이아웃 또는 마스터 관계를 찾을 수 없습니다")
	}
	return found, nil
}

func validateStructureRoot(file *zip.File, name string) error {
	data, err := readPart(file, 4<<20)
	if err != nil {
		return err
	}
	_, _, err = locateStructureChildren(data, xml.Name{Space: presentationNS, Local: name}, nil)
	return err
}

func structureReferences(parts map[string]*zip.File) (map[string][]structureReference, error) {
	references := make(map[string][]structureReference)
	for name, part := range parts {
		base, ok := structureRelationshipBase(name)
		if !ok {
			continue
		}
		rels, err := readRelationships(part)
		if err != nil {
			return nil, err
		}
		for _, rel := range rels {
			if rel.Mode == "External" {
				continue
			}
			destination, err := relationshipTarget(base, rel)
			if err != nil {
				return nil, fmt.Errorf("내부 PPTX 관계를 확인할 수 없습니다: %w", err)
			}
			destination = strings.ToLower(destination)
			references[destination] = append(references[destination], structureReference{name, rel.ID, rel.Type})
		}
	}
	return references, nil
}

func structureRelationshipBase(name string) (string, bool) {
	if name == "_rels/.rels" {
		return "", true
	}
	directory := path.Dir(name)
	if path.Base(directory) == "_rels" && strings.HasSuffix(path.Base(name), ".rels") {
		return path.Dir(directory), true
	}
	return "", false
}

func starterSlideXML(presentation []byte) (string, error) {
	var layout struct {
		Sizes []struct {
			CX int64 `xml:"cx,attr"`
			CY int64 `xml:"cy,attr"`
		} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldSz"`
	}
	if err := xml.Unmarshal(presentation, &layout); err != nil {
		return "", err
	}
	if len(layout.Sizes) != 1 || layout.Sizes[0].CX < 914400 || layout.Sizes[0].CY < 914400 ||
		layout.Sizes[0].CX > math.MaxInt32 || layout.Sizes[0].CY > math.MaxInt32 {
		return "", fmt.Errorf("지원하는 슬라이드 크기를 확인할 수 없습니다")
	}
	size := layout.Sizes[0]
	x, y := size.CX/12, size.CY/12
	cx, cy := size.CX-2*x, min(int64(548640), size.CY-y)
	return fmt.Sprintf(`<p:sld xmlns:p="%s" xmlns:a="%s" showMasterSp="0">
<p:cSld><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>
<p:sp><p:nvSpPr><p:cNvPr id="2" name="Title"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>
<p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/></p:spPr>
<p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:r><a:rPr lang="ko-KR" sz="1800"/><a:t>새 슬라이드</a:t></a:r></a:p></p:txBody>
</p:sp></p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`,
		presentationNS, drawingNS, x, y, cx, cy), nil
}

// Locate complete children of a known root plus the insertion offset before its end.
func locateStructureChildren(data []byte, root xml.Name, match func(xml.StartElement) bool) ([]textRun, int, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var children []textRun
	depth, closing, opening := 0, -1, -1
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, 0, err
		}
		switch item := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 && (closing != -1 || item.Name != root) {
				return nil, 0, fmt.Errorf("PPTX 구성 XML의 루트를 확인할 수 없습니다")
			}
			if depth > 128 {
				return nil, 0, fmt.Errorf("PPTX 구성 XML 구조가 너무 깊습니다")
			}
			if depth == 2 && match != nil && match(item) {
				opening = start
			}
		case xml.EndElement:
			if depth == 2 && opening != -1 {
				children = append(children, textRun{start: opening, end: int(decoder.InputOffset())})
				opening = -1
			}
			if depth == 1 {
				closing = start
			}
			depth--
		}
	}
	if closing == -1 {
		return nil, 0, fmt.Errorf("PPTX 구성 XML을 확인할 수 없습니다")
	}
	return children, closing, nil
}

func escapedXML(raw string) string {
	var output bytes.Buffer
	_ = xml.EscapeText(&output, []byte(raw))
	return output.String()
}

func replaceStructureRange(data []byte, start, end int, replacement string) []byte {
	result := make([]byte, 0, len(data)-(end-start)+len(replacement))
	result = append(result, data[:start]...)
	result = append(result, replacement...)
	return append(result, data[end:]...)
}

func writeStructureParts(archive *zip.Reader, plan structureParts) ([]byte, error) {
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	if err := writer.SetComment(archive.Comment); err != nil {
		return nil, err
	}
	for _, entry := range archive.File {
		if plan.removed[entry.Name] {
			continue
		}
		updated, changed := plan.changes[entry.Name]
		if !changed {
			if err := writer.Copy(entry); err != nil {
				return nil, err
			}
			continue
		}
		header := entry.FileHeader
		member, err := writer.CreateHeader(&header)
		if err != nil {
			return nil, err
		}
		if _, err := member.Write(updated); err != nil {
			return nil, err
		}
	}
	for _, next := range plan.added {
		member, err := writer.Create(next.name)
		if err != nil {
			return nil, err
		}
		if _, err := member.Write(next.content); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}
