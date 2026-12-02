package pptx

import (
	"archive/zip"
	"encoding/xml"
	"path"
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
	part string
}

type layoutRef struct {
	Relationship string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
}

// Catalog entries must be listed by a registered master and have an unambiguous
// reciprocal internal relationship. A malformed or very large catalog must
// not block opening or ordinary text editing for existing slides.
func loadRegisteredLayouts(parts map[string]*zip.File, main string) []registeredLayout {
	var budget uint64 = 16 << 20
	read := func(name string, value any) bool {
		part := parts[name]
		if part == nil || part.UncompressedSize64 > budget {
			return false
		}
		budget -= part.UncompressedSize64
		raw, err := readPart(part, 2<<20)
		return err == nil && xml.Unmarshal(raw, value) == nil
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
	if !read(main, &catalog) || len(catalog.Masters) > 24 {
		return nil
	}
	var types struct {
		XMLName   xml.Name `xml:"http://schemas.openxmlformats.org/package/2006/content-types Types"`
		Overrides []struct {
			Name string `xml:"PartName,attr"`
			Type string `xml:"ContentType,attr"`
		} `xml:"http://schemas.openxmlformats.org/package/2006/content-types Override"`
	}
	if !read(contentTypeFile, &types) {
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
	attempts := 0
	for masterIndex, entry := range catalog.Masters {
		master := resolve(main, entry.Relationship, "slideMaster", mainRels)
		if master == "" || overrides["/"+master] != slideMasterPartType || seen[master] {
			continue
		}
		seen[master] = true
		var contents struct {
			XMLName xml.Name    `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldMaster"`
			Layouts []layoutRef `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldLayoutIdLst>sldLayoutId"`
		}
		if !read(master, &contents) {
			continue
		}
		masterRels, err := readRels(partRelationshipsName(master))
		if err != nil {
			continue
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
				XMLName  xml.Name `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldLayout"`
				Type     string   `xml:"type,attr"`
				Contents struct {
					Name string `xml:"name,attr"`
				} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main cSld"`
			}
			if !read(target, &layout) {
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
			name, kind := strings.TrimSpace(layout.Contents.Name), strings.TrimSpace(layout.Type)
			if len(name) > 192 || !validText(name) {
				name = ""
			}
			if len(kind) > 48 || !validText(kind) {
				kind = ""
			}
			layouts = append(layouts, registeredLayout{SlideLayout: SlideLayout{
				ID: len(layouts) + 1, Name: name, Type: kind, Master: masterIndex + 1,
			}, part: target})
		}
	}
	return layouts
}
