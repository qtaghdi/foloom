package pptx

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
)

// A custom show is an ordered list of presentation relationship IDs. The
// main slide order can change without touching this list or its targets.
func customSlideShows(data []byte, slides map[string]bool) (map[uint64]bool, map[string]bool, error) {
	var deck struct {
		Shows struct {
			Entries []struct {
				Name       string     `xml:"name,attr"`
				Attributes []xml.Attr `xml:",any,attr"`
				List       []struct {
					Slides []struct {
						Attributes []xml.Attr `xml:",any,attr"`
						Other      []struct{} `xml:",any"`
					} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sld"`
					Other []struct{} `xml:",any"`
				} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldLst"`
				Extensions []struct{} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main extLst"`
				Other      []struct{} `xml:",any"`
			} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main custShow"`
			Other []struct{} `xml:",any"`
		} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main custShowLst"`
	}
	if err := xml.Unmarshal(data, &deck); err != nil {
		return nil, nil, err
	}
	invalid := fmt.Errorf("PPTX 사용자 지정 쇼의 슬라이드 관계를 확인할 수 없습니다")
	if len(deck.Shows.Other) != 0 {
		return nil, nil, invalid
	}
	ids := make(map[uint64]bool, len(deck.Shows.Entries))
	references := make(map[string]bool)
	for _, show := range deck.Shows.Entries {
		id, ok := customShowID(show.Attributes)
		if !ok || ids[id] || len(show.List) != 1 || len(show.Other) != 0 ||
			len(show.Extensions) > 1 || strings.TrimSpace(show.Name) == "" {
			return nil, nil, invalid
		}
		ids[id] = true
		list := show.List[0]
		if len(list.Slides) == 0 || len(list.Other) != 0 {
			return nil, nil, invalid
		}
		for _, slide := range list.Slides {
			relation, ok := customShowSlideRelation(slide.Attributes)
			if !ok || !slides[relation] || len(slide.Other) != 0 {
				return nil, nil, invalid
			}
			references[relation] = true
		}
	}
	return ids, references, nil
}

func customShowSlideRelation(attributes []xml.Attr) (string, bool) {
	var relation string
	for _, attr := range attributes {
		if attr.Name.Space == "xmlns" || attr.Name == (xml.Name{Local: "xmlns"}) {
			continue
		}
		if attr.Name != (xml.Name{Space: officeRelNS, Local: "id"}) || attr.Value == "" || relation != "" {
			return "", false
		}
		relation = attr.Value
	}
	return relation, relation != ""
}

func customShowID(attributes []xml.Attr) (uint64, bool) {
	var value string
	var seen bool
	for _, attr := range attributes {
		if attr.Name != (xml.Name{Local: "id"}) {
			continue
		}
		if seen {
			return 0, false
		}
		value, seen = attr.Value, true
	}
	id, err := strconv.ParseUint(strings.TrimSpace(value), 10, 32)
	return id, err == nil
}

// Impress uses the number in the relative slide part target as a position
// when importing a custom show. Keep that target consistent with the new
// main order so both relationship-based and positional readers see the
// original show without renaming package parts or rewriting relationships.
func checkCustomShowPositions(shown map[string]bool, relations []relationship, order []structureIdentity) error {
	if len(shown) == 0 {
		return nil
	}
	positions := make(map[string]int, len(shown))
	for index, slide := range order {
		if shown[slide.Relation] {
			positions[slide.Relation] = index + 1
		}
	}
	invalid := fmt.Errorf("사용자 지정 쇼의 슬라이드 위치가 달라질 수 있어 구성을 변경할 수 없습니다")
	if len(positions) != len(shown) {
		return invalid
	}
	for _, rel := range relations {
		position := positions[rel.ID]
		if position == 0 {
			continue
		}
		expected := "slides/slide" + strconv.Itoa(position) + ".xml"
		if rel.Type != officeRelNS+"/slide" || rel.Target != expected || (rel.Mode != "" && rel.Mode != "Internal") {
			return invalid
		}
		delete(positions, rel.ID)
	}
	if len(positions) != 0 {
		return invalid
	}
	return nil
}
