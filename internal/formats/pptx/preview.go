package pptx

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path"
	"sort"
)

type ObjectPreview struct {
	Kind string    `json:"kind"`
	Run  int       `json:"run,omitempty"`
	Text TextStyle `json:"text,omitempty"`
}

const previousBasicShapeFill = `<a:solidFill><a:srgbClr val="BADFE8"/></a:solidFill><a:ln><a:solidFill><a:srgbClr val="15465A"/></a:solidFill></a:ln>`

// Recognize the direct appearance emitted by native authoring. Appearance is
// independent of editing permission, and unsupported OOXML stays a layout box.
func (tree authoringTree) attachPreview(objects []objectPart, runs []textRun, data []byte) {
	byID := make(map[uint32]int, len(objects))
	for i := range objects {
		byID[objects[i].ID] = i
	}
	for _, member := range tree.members {
		pos, usable := byID[member.id]
		if !usable || member.kind() == "" {
			continue
		}
		body := data[member.span.start:member.span.end]
		kind := member.kind()
		if kind == "picture" {
			if bytes.Contains(body, []byte(`<a:stretch><a:fillRect/></a:stretch></p:blipFill>`)) &&
				!bytes.Contains(body, []byte(`<a:srcRect`)) &&
				bytes.Contains(body, []byte(`</a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr>`)) {
				objects[pos].Preview = &ObjectPreview{Kind: kind}
				objects[pos].pictureRelationship = member.embedID
			}
			continue
		}
		if member.styleValue == nil || !bytes.Contains(body, []byte(`<a:bodyPr wrap="square"/><a:lstStyle/><a:p><a:r>`)) {
			continue
		}
		if kind == "textBox" {
			if !bytes.Contains(body, []byte(transparentShapeFill+`</p:spPr>`)) {
				continue
			}
		} else if !bytes.Contains(body, []byte(basicShapeFill+`</p:spPr>`)) &&
			!bytes.Contains(body, []byte(previousBasicShapeFill+`</p:spPr>`)) {
			continue
		}
		i := sort.Search(len(runs), func(i int) bool { return runs[i].start >= member.span.start })
		if i == len(runs) || runs[i].end > member.span.end {
			continue
		}
		objects[pos].Preview = &ObjectPreview{Kind: kind, Run: i + 1, Text: *member.styleValue}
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
