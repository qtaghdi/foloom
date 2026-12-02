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

func slideOrderPatch(data []byte, order []int) (string, []textRun, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", nil, err
	}
	parts := make(map[string]*zip.File, len(archive.File))
	for _, file := range archive.File {
		parts[file.Name] = file
	}
	relationships, err := readRelationships(parts["_rels/.rels"])
	if err != nil {
		return "", nil, err
	}
	main, err := presentationPart(parts, relationships)
	if err != nil {
		return "", nil, err
	}
	content, err := readPart(parts[main], 2<<20)
	if err != nil {
		return "", nil, err
	}
	list, err := readSlideList(content)
	if err != nil {
		return "", nil, err
	}
	if len(order) == 0 || len(order) != len(list.spans) {
		return "", nil, fmt.Errorf("현재 슬라이드 번호를 모두 한 번씩 지정하세요")
	}
	seen := make([]bool, len(order))
	var edits []textRun
	for position, slide := range order {
		if slide < 1 || slide > len(order) || seen[slide-1] {
			return "", nil, fmt.Errorf("현재 슬라이드 번호를 모두 한 번씩 지정하세요")
		}
		seen[slide-1] = true
		if slide == position+1 {
			continue
		}
		source, target := list.spans[slide-1], list.spans[position]
		target.text = string(content[source.start:source.end])
		target.raw = true
		edits = append(edits, target)
	}
	if len(edits) == 0 {
		return main, nil, nil
	}
	if list.hasSections {
		return "", nil, fmt.Errorf("구역이 있는 PPTX에서는 순서를 바꿀 수 없습니다")
	}
	relations, err := readRelationships(parts[partRelationshipsName(main)])
	if err != nil {
		return "", nil, err
	}
	rangedShow, err := presentationShowHasRange(parts, main, relations, list.showIDs)
	if err != nil {
		return "", nil, err
	}
	if rangedShow {
		return "", nil, fmt.Errorf("재생 범위가 지정된 PPTX에서는 순서를 바꿀 수 없습니다")
	}
	if len(list.showSlides) != 0 {
		reordered := make([]structureIdentity, len(order))
		for position, slide := range order {
			reordered[position] = list.identities[slide-1]
		}
		if err := checkCustomShowPositions(list.showSlides, relations, reordered); err != nil {
			return "", nil, err
		}
	}
	return main, edits, nil
}

type presentationSlideList struct {
	spans       []textRun
	identities  []structureIdentity
	hasSections bool
	showIDs     map[uint64]bool
	showSlides  map[string]bool
}

// Record complete sibling slide ID elements so their byte ranges can move
// without reserializing IDs, namespace declarations, or extensions.
func readSlideList(data []byte) (presentationSlideList, error) {
	presentation := xml.Name{Space: presentationNS, Local: "presentation"}
	list := xml.Name{Space: presentationNS, Local: "sldIdLst"}
	slideID := xml.Name{Space: presentationNS, Local: "sldId"}
	customShows := xml.Name{Space: presentationNS, Local: "custShowLst"}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var result presentationSlideList
	var depth int
	var rootSeen, listSeen, inList, hasCustomShows bool
	identifiers := make(map[uint64]bool)
	relationships := make(map[string]bool)
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return presentationSlideList{}, err
		}
		switch item := token.(type) {
		case xml.StartElement:
			depth++
			if depth > 128 {
				return presentationSlideList{}, fmt.Errorf("PPTX 프레젠테이션 구조가 너무 깊습니다")
			}
			if depth == 1 {
				if rootSeen || item.Name != presentation {
					return presentationSlideList{}, fmt.Errorf("잘못된 PPTX 프레젠테이션 XML입니다")
				}
				rootSeen = true
			}
			result.hasSections = result.hasSections || item.Name.Local == "sectionLst"
			if item.Name == customShows {
				if depth != 2 || hasCustomShows {
					return presentationSlideList{}, fmt.Errorf("PPTX 사용자 지정 쇼 목록을 확인할 수 없습니다")
				}
				hasCustomShows = true
			}
			if depth == 2 && item.Name == list {
				if listSeen {
					return presentationSlideList{}, fmt.Errorf("PPTX에 슬라이드 목록이 여러 개 있습니다")
				}
				listSeen, inList = true, true
			}
			if depth == 3 && inList {
				id, relation, ok := slideIdentifiers(item)
				if item.Name != slideID || !ok || identifiers[id] || relationships[relation] {
					return presentationSlideList{}, fmt.Errorf("PPTX 슬라이드 ID 또는 관계 ID를 확인할 수 없습니다")
				}
				identifiers[id], relationships[relation] = true, true
				result.identities = append(result.identities, structureIdentity{ID: id, Relation: relation})
				result.spans = append(result.spans, textRun{start: start})
			}
		case xml.EndElement:
			if inList && depth == 3 {
				result.spans[len(result.spans)-1].end = int(decoder.InputOffset())
			}
			if inList && depth == 2 {
				inList = false
			}
			depth--
		case xml.CharData:
			if inList && depth == 2 && len(bytes.TrimSpace(item)) != 0 {
				return presentationSlideList{}, fmt.Errorf("PPTX 슬라이드 목록에 지원하지 않는 내용이 있습니다")
			}
		}
	}
	if hasCustomShows {
		showIDs, references, err := customSlideShows(data, relationships)
		if err != nil {
			return presentationSlideList{}, err
		}
		result.showIDs, result.showSlides = showIDs, references
	}
	return result, nil
}

func slideIdentifiers(item xml.StartElement) (uint64, string, bool) {
	var rawID, relation string
	var idSeen, relationSeen bool
	for _, attr := range item.Attr {
		switch attr.Name {
		case xml.Name{Local: "id"}:
			if idSeen {
				return 0, "", false
			}
			rawID, idSeen = attr.Value, true
		case xml.Name{Space: officeRelNS, Local: "id"}:
			if relationSeen {
				return 0, "", false
			}
			relation, relationSeen = attr.Value, true
		}
	}
	id, err := strconv.ParseUint(strings.TrimSpace(rawID), 10, 32)
	return id, relation, err == nil && id >= 256 && id <= math.MaxInt32 && relation != ""
}

func presentationShowHasRange(parts map[string]*zip.File, main string, rels []relationship, showIDs map[uint64]bool) (bool, error) {
	base := path.Dir(main)
	var propertyName string
	for _, rel := range rels {
		if rel.Type != officeRelNS+"/presProps" {
			continue
		}
		if propertyName != "" {
			return false, fmt.Errorf("PPTX 프레젠테이션 속성 구성을 확인할 수 없습니다")
		}
		target, err := relationshipTarget(base, rel)
		if err != nil {
			return false, err
		}
		propertyName = target
	}
	if propertyName == "" {
		return false, nil
	}
	content, err := readPart(parts[propertyName], 1<<20)
	if err != nil {
		return false, err
	}
	var props struct {
		XMLName xml.Name `xml:"http://schemas.openxmlformats.org/presentationml/2006/main presentationPr"`
		Shows   []struct {
			Range  *struct{} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldRg"`
			All    *struct{} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldAll"`
			Custom []struct {
				Attributes []xml.Attr `xml:",any,attr"`
			} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main custShow"`
		} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main showPr"`
	}
	if err := xml.Unmarshal(content, &props); err != nil {
		return false, err
	}
	for _, show := range props.Shows {
		if show.Range != nil {
			return true, nil
		}
		if len(show.Custom) != 0 {
			id, ok := customShowID(show.Custom[0].Attributes)
			if !ok || !showIDs[id] || len(show.Custom) != 1 || show.All != nil {
				return false, fmt.Errorf("PPTX에서 선택된 사용자 지정 쇼를 확인할 수 없습니다")
			}
		}
	}
	return false, nil
}
