package pptx

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/xml"
	"os"
	"path"
	"sort"
	"strings"
)

type ObjectTextPreview struct {
	Run        int       `json:"run"`
	Text       TextStyle `json:"text"`
	TextColor  string    `json:"textColor"`
	FontFamily string    `json:"fontFamily"`
}

type ObjectPreview struct {
	Kind        string              `json:"kind"`
	TextRuns    []ObjectTextPreview `json:"textRuns,omitempty"`
	Run         int                 `json:"run,omitempty"`
	Text        TextStyle           `json:"text,omitempty"`
	Fill        string              `json:"fill,omitempty"`
	Stroke      string              `json:"stroke,omitempty"`
	StrokeWidth int                 `json:"strokeWidth,omitempty"`
	TextColor   string              `json:"textColor,omitempty"`
	FontFamily  string              `json:"fontFamily,omitempty"`
	Insets      [4]int              `json:"insets,omitempty"`
	Horizontal  string              `json:"horizontal,omitempty"`
	Vertical    string              `json:"vertical,omitempty"`
	NoWrap      bool                `json:"noWrap,omitempty"`
}

// Appearance is independent of editing permission. Unsupported OOXML stays a layout box.
func (tree authoringTree) attachPreview(objects []objectPart, runs []textRun, data []byte) {
	byID := make(map[uint32]int, len(objects))
	for i := range objects {
		byID[objects[i].ID] = i
	}
	for _, member := range tree.members {
		pos, usable := byID[member.id]
		if !usable {
			continue
		}
		if member.picture {
			body := data[member.span.start:member.span.end]
			if member.kind() == "picture" &&
				bytes.Contains(body, []byte(`<a:stretch><a:fillRect/></a:stretch></p:blipFill>`)) &&
				!bytes.Contains(body, []byte(`<a:srcRect`)) &&
				bytes.Contains(body, []byte(`</a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr>`)) {
				objects[pos].Preview = &ObjectPreview{Kind: "picture"}
				objects[pos].pictureRelationship = member.embedID
			}
			continue
		}
		appearance := member.plainAppearance()
		if appearance == nil {
			continue
		}
		if member.runs > 0 {
			i := sort.Search(len(runs), func(i int) bool { return runs[i].start >= member.span.start })
			end := i + member.runs
			if end > len(runs) || runs[end-1].end > member.span.end ||
				end < len(runs) && runs[end].start < member.span.end {
				continue
			}
			if len(appearance.TextRuns) == 0 {
				appearance.Run = i + 1
			}
			for index := range appearance.TextRuns {
				appearance.TextRuns[index].Run = i + index + 1
			}
		}
		objects[pos].Preview = appearance
	}
}

const maxPreviewPictureBytes = 2 << 20

func (s *Session) PicturePreview(ctx context.Context, revision, slideNumber int, objectID uint32) ([]byte, string, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, "", os.ErrClosed
	}
	if revision != s.revision {
		s.mu.Unlock()
		return nil, "", ErrConflict
	}
	if slideNumber <= 0 || slideNumber > len(s.slides) {
		s.mu.Unlock()
		return nil, "", os.ErrNotExist
	}
	slide := s.slides[slideNumber-1]
	embed := ""
	for _, object := range slide.objects {
		if object.ID == objectID {
			embed = object.pictureRelationship
			break
		}
	}
	data := s.data
	s.mu.Unlock()
	if embed == "" {
		return nil, "", os.ErrNotExist
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, "", err
	}
	member := func(name string) *zip.File {
		for _, part := range reader.File {
			if part.Name == name {
				return part
			}
		}
		return nil
	}
	rels, err := readRelationships(member(partRelationshipsName(slide.name)))
	if err != nil {
		return nil, "", err
	}
	for _, rel := range rels {
		if rel.ID != embed || rel.Type != officeRelNS+"/image" {
			continue
		}
		target, err := relationshipTarget(path.Dir(slide.name), rel)
		if err != nil {
			return nil, "", err
		}
		raw, err := readPart(member(target), maxPreviewPictureBytes)
		if err != nil {
			return nil, "", err
		}
		_, kind, err := pictureConfig(raw, maxPreviewPictureBytes)
		if err != nil {
			return nil, "", err
		}
		return raw, "image/" + kind, nil
	}
	return nil, "", os.ErrNotExist
}

// directSlideBackground reads an explicit, unmodified sRGB slide background.
func directSlideBackground(data []byte) string {
	var slide struct {
		Canvas []struct {
			Background []struct {
				Properties []struct {
					Fill []struct {
						Color []struct {
							Value     string `xml:"val,attr"`
							Modifiers string `xml:",innerxml"`
						} `xml:"http://schemas.openxmlformats.org/drawingml/2006/main srgbClr"`
					} `xml:"http://schemas.openxmlformats.org/drawingml/2006/main solidFill"`
				} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main bgPr"`
			} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main bg"`
		} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main cSld"`
	}
	if xml.Unmarshal(data, &slide) != nil || len(slide.Canvas) != 1 || len(slide.Canvas[0].Background) != 1 {
		return ""
	}
	properties := slide.Canvas[0].Background[0].Properties
	if len(properties) != 1 || len(properties[0].Fill) != 1 || len(properties[0].Fill[0].Color) != 1 {
		return ""
	}
	color := properties[0].Fill[0].Color[0]
	if strings.TrimSpace(color.Modifiers) != "" {
		return ""
	}
	return previewRGB(color.Value)
}

func previewRGB(value string) string {
	if len(value) != 6 {
		return ""
	}
	if _, err := hex.DecodeString(value); err != nil {
		return ""
	}
	return "#" + strings.ToUpper(value)
}
