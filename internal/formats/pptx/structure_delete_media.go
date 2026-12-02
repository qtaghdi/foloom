package pptx

import (
	"encoding/xml"
	"fmt"
	"path"
	"slices"
	"strings"
)

const notesSlidePartType = "application/vnd.openxmlformats-officedocument.presentationml.notesSlide+xml"

type slideDeletionNotes struct {
	name, slideBacklink string
	containsText        bool
}

func (s *slideStructure) slideDeletionNotes(slide string, links []relationship) (slideDeletionNotes, error) {
	var notes slideDeletionNotes
	var imageTypes slideImageTypes
	for _, link := range links {
		switch link.Type {
		case officeRelNS + "/slideLayout":
			// The layout and master were validated by reusableLayout.
		case officeRelNS + "/image":
			image, err := relationshipTarget(path.Dir(slide), link)
			if err != nil {
				return notes, fmt.Errorf("연결된 그림 개체를 확인할 수 없습니다")
			}
			if imageTypes.defaults == nil {
				imageTypes, err = readSlideImageTypes(s.contentTypes)
				if err != nil {
					return notes, err
				}
			}
			raw, err := readPart(s.parts[image], maxPreviewPictureBytes)
			if err != nil {
				return notes, fmt.Errorf("연결된 그림 개체를 확인할 수 없습니다")
			}
			_, kind, err := pictureConfig(raw, maxPreviewPictureBytes)
			if err != nil || imageTypes.forPart(image) != "image/"+kind {
				return notes, fmt.Errorf("연결된 PNG 또는 JPEG 그림 개체를 확인할 수 없습니다")
			}
		case officeRelNS + "/notesSlide":
			if notes.name != "" {
				return notes, fmt.Errorf("발표자 노트 관계가 여러 개입니다")
			}
			var err error
			notes, err = s.exclusiveSlideNotes(slide, link)
			if err != nil {
				return notes, err
			}
		default:
			return notes, fmt.Errorf("다른 개체를 연결하는 슬라이드는 삭제할 수 없습니다")
		}
	}
	return notes, nil
}

type slideImageTypes struct {
	defaults  map[string]string
	overrides map[string]string
}

func readSlideImageTypes(data []byte) (slideImageTypes, error) {
	types := slideImageTypes{defaults: make(map[string]string), overrides: make(map[string]string)}
	_, _, err := locateStructureChildren(data, xml.Name{Space: contentTypeNS, Local: "Types"}, func(element xml.StartElement) bool {
		key := ""
		var entries map[string]string
		switch element.Name {
		case xml.Name{Space: contentTypeNS, Local: "Default"}:
			key = unqualifiedAttr(element, "Extension")
			entries = types.defaults
		case xml.Name{Space: contentTypeNS, Local: "Override"}:
			key = unqualifiedAttr(element, "PartName")
			entries = types.overrides
		default:
			return false
		}
		key = strings.ToLower(key)
		kind := unqualifiedAttr(element, "ContentType")
		if _, exists := entries[key]; exists {
			kind = "" // An ambiguous package declaration cannot identify a picture.
		}
		entries[key] = kind
		return false
	})
	return types, err
}

func (types slideImageTypes) forPart(part string) string {
	if kind, exists := types.overrides[strings.ToLower("/"+part)]; exists {
		return kind
	}
	return types.defaults[strings.ToLower(strings.TrimPrefix(path.Ext(part), "."))]
}

func (s *slideStructure) exclusiveSlideNotes(slide string, link relationship) (slideDeletionNotes, error) {
	refError := fmt.Errorf("공유되거나 연결을 확인할 수 없는 발표자 노트가 있습니다")
	name, err := relationshipTarget(path.Dir(slide), link)
	if err != nil {
		return slideDeletionNotes{}, refError
	}
	notesRels := partRelationshipsName(name)
	owners := s.referencedBy[strings.ToLower(name)]
	if len(owners) != 1 || owners[0] != (structureReference{partRelationshipsName(slide), link.ID, officeRelNS + "/notesSlide"}) ||
		len(s.referencedBy[strings.ToLower(notesRels)]) != 0 {
		return slideDeletionNotes{}, refError
	}
	raw, err := readPart(s.parts[name], 512<<10)
	if err != nil {
		return slideDeletionNotes{}, err
	}
	if _, _, err := locateStructureChildren(raw, xml.Name{Space: presentationNS, Local: "notes"}, nil); err != nil {
		return slideDeletionNotes{}, err
	}
	links, err := readRelationships(s.parts[notesRels])
	if err != nil {
		return slideDeletionNotes{}, err
	}
	var backlink, notesMaster string
	for _, noteLink := range links {
		target, err := relationshipTarget(path.Dir(name), noteLink)
		if err != nil {
			return slideDeletionNotes{}, refError
		}
		switch noteLink.Type {
		case officeRelNS + "/slide":
			if backlink != "" || target != slide {
				return slideDeletionNotes{}, refError
			}
			backlink = noteLink.ID
		case officeRelNS + "/notesMaster":
			if notesMaster != "" || target != uniqueRelatedPart(s.rels, s.main, "notesMaster") {
				return slideDeletionNotes{}, refError
			}
			if err := validateStructureRoot(s.parts[target], "notesMaster"); err != nil {
				return slideDeletionNotes{}, err
			}
			notesMaster = target
		default:
			return slideDeletionNotes{}, fmt.Errorf("다른 개체를 연결하는 발표자 노트가 있습니다")
		}
	}
	if backlink == "" {
		return slideDeletionNotes{}, refError
	}
	containsText := slices.ContainsFunc(scanNotesText(raw, true), func(run textRun) bool { return strings.TrimSpace(run.text) != "" })
	return slideDeletionNotes{name: name, slideBacklink: backlink, containsText: containsText}, nil
}

func (s *slideStructure) removeSlideContentTypes(slide, notes string) ([]byte, error) {
	expected := map[string]string{strings.ToLower("/" + slide): slidePartType}
	if notes != "" {
		expected[strings.ToLower("/"+notes)] = notesSlidePartType
	}
	mismatched := false
	spans, _, err := locateStructureChildren(s.contentTypes, xml.Name{Space: contentTypeNS, Local: "Types"}, func(element xml.StartElement) bool {
		if element.Name != (xml.Name{Space: contentTypeNS, Local: "Override"}) {
			return false
		}
		part := strings.ToLower(unqualifiedAttr(element, "PartName"))
		kind, exists := expected[part]
		if !exists {
			return false
		}
		expected[part] = "" // A second declaration for the same part is invalid.
		mismatched = mismatched || kind != unqualifiedAttr(element, "ContentType") || kind == ""
		return true
	})
	if err != nil {
		return nil, err
	}
	if mismatched || len(spans) != len(expected) {
		return nil, fmt.Errorf("삭제할 슬라이드 또는 발표자 노트의 구성 유형을 확인할 수 없습니다")
	}
	result := s.contentTypes
	for _, span := range slices.Backward(spans) {
		result = replaceStructureRange(result, span.start, span.end, "")
	}
	return result, nil
}
