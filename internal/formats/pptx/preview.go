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
	Rotation    int                 `json:"rotation,omitempty"`
	Crop        [4]int              `json:"crop,omitzero"`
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
func (tree authoringTree) attachPreview(objects []objectPart, runs []textRun) {
	byID := make(map[uint32]int, len(objects))
	for i := range objects {
		byID[objects[i].ID] = i
	}
	for _, member := range tree.members {
		if pos, present := byID[member.id]; present {
			attachMemberPreview(member, &objects[pos], runs)
		}
	}
}

func attachMemberPreview(member canvasMember, object *objectPart, runs []textRun) {
	object.Layer = member.span.start
	if member.picture {
		if appearance := member.pictureAppearance(); appearance != nil {
			object.Preview = appearance
			object.pictureRelationship = member.embedID
		}
		return
	}
	appearance := member.plainAppearance()
	if appearance == nil {
		return
	}
	if member.runs > 0 {
		start := sort.Search(len(runs), func(i int) bool { return runs[i].start >= member.span.start })
		end := start + member.runs
		if end > len(runs) || runs[end-1].end > member.span.end ||
			end < len(runs) && runs[end].start < member.span.end {
			return
		}
		if len(appearance.TextRuns) == 0 {
			appearance.Run = start + 1
		}
		for index := range appearance.TextRuns {
			appearance.TextRuns[index].Run = start + index + 1
		}
	}
	object.Preview = appearance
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
	for _, objects := range [][]objectPart{slide.objects, slide.groupedObjects} {
		for _, object := range objects {
			if object.ID == objectID {
				embed = object.pictureRelationship
				break
			}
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

type previewCanvas struct {
	Name       string `xml:"name,attr"`
	Background []struct {
		Properties []struct {
			Fill []struct {
				Colors []previewThemeColor `xml:",any"`
			} `xml:"http://schemas.openxmlformats.org/drawingml/2006/main solidFill"`
		} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main bgPr"`
	} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main bg"`
}

type flatBackground struct {
	color, scheme string
	defined       bool
	masterMapping bool
}

// An explicit but unsupported fill stops inheritance. Otherwise the editor
// could silently display a master color behind a custom image or gradient.
func previewBackground(canvas []previewCanvas) flatBackground {
	if len(canvas) != 1 {
		return flatBackground{defined: true}
	}
	backgrounds := canvas[0].Background
	if len(backgrounds) == 0 {
		return flatBackground{}
	}
	result := flatBackground{defined: true}
	if len(backgrounds) != 1 || len(backgrounds[0].Properties) != 1 {
		return result
	}
	fill := backgrounds[0].Properties[0].Fill
	if len(fill) != 1 || len(fill[0].Colors) != 1 {
		return result
	}
	color := fill[0].Colors[0]
	if color.XMLName.Space != drawingNS || strings.TrimSpace(color.Inner) != "" {
		return result
	}
	switch color.XMLName.Local {
	case "srgbClr":
		result.color = previewRGB(color.Value)
	case "schemeClr":
		if themePhysicalSlot(color.Value) || themeMappingSlot(color.Value) {
			result.scheme = color.Value
		}
	}
	return result
}

func slideBackground(data []byte) flatBackground {
	var slide struct {
		Canvas            []previewCanvas           `xml:"http://schemas.openxmlformats.org/presentationml/2006/main cSld"`
		ColorMapOverrides []previewColorMapOverride `xml:"http://schemas.openxmlformats.org/presentationml/2006/main clrMapOvr"`
	}
	if xml.Unmarshal(data, &slide) != nil {
		return flatBackground{defined: true}
	}
	background := previewBackground(slide.Canvas)
	background.masterMapping = usesMasterColors(slide.ColorMapOverrides)
	return background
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
