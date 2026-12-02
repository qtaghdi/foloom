package pptx

import (
	"bytes"
	"encoding/xml"
	"io"
	"math"
	"slices"
	"strconv"
)

const (
	maxPreviewGroupDepth    = 4
	maxGroupedPreviewLeaves = 12000
)

type groupPreviewTransform struct {
	depth       int
	invalid     bool
	transform   bool
	coordinates [4][2]int64
	seen        [4]bool
}

type groupPreviewLeaf struct {
	depth    int
	groups   []*groupPreviewTransform
	member   canvasMember
	geometry objectScan
}

func scanGroupedPreviews(data []byte, runs []textRun) ([]objectPart, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var stack []xml.Name
	var groups []*groupPreviewTransform
	var leaves []*groupPreviewLeaf
	var leaf *groupPreviewLeaf
	ids := map[uint32]int{}
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch node := token.(type) {
		case xml.StartElement:
			stack = append(stack, node.Name)
			depth := len(stack)
			if node.Name == (xml.Name{Space: presentationNS, Local: "cNvPr"}) {
				ids[objectID(node)]++
			}
			var parent *groupPreviewTransform
			if len(groups) > 0 {
				parent = groups[len(groups)-1]
			}
			direct := parent != nil && depth == parent.depth+1
			if node.Name == (xml.Name{Space: presentationNS, Local: "grpSp"}) &&
				(direct || depth == 4 && slices.Equal(stack[:3], objectTreePath[:])) {
				groups = append(groups, &groupPreviewTransform{depth: depth, invalid: len(groups) >= maxPreviewGroupDepth})
			} else if direct && len(groups) <= maxPreviewGroupDepth && node.Name.Space == presentationNS && (node.Name.Local == "sp" || node.Name.Local == "pic") {
				leaf = &groupPreviewLeaf{depth: depth, groups: slices.Clone(groups)}
				leaf.member.span.start = start
				leaf.member.picture = node.Name.Local == "pic"
				if leaf.member.picture {
					leaf.geometry = objectScan{properties: "nvPicPr"}
					leaf.geometry.Kind = "picture"
					leaf.member.picturePreview = &pictureShapeScan{}
				} else {
					leaf.geometry = objectScan{properties: "nvSpPr"}
					leaf.geometry.Kind = "shape"
					leaf.member.preview = newPlainShapeScan()
				}
			} else if leaf != nil && depth > leaf.depth {
				end := int(decoder.InputOffset())
				leaf.visit(stack[leaf.depth:], node, data[start:end], start)
			} else if parent != nil && depth > parent.depth {
				parent.visit(stack[parent.depth:], node)
			}
		case xml.EndElement:
			depth := len(stack)
			if leaf != nil && leaf.depth == depth {
				leaf.member.span.end = int(decoder.InputOffset())
				if len(leaves) == maxGroupedPreviewLeaves {
					return nil, nil
				}
				leaves = append(leaves, leaf)
				leaf = nil
			}
			if len(groups) > 0 && groups[len(groups)-1].depth == depth {
				groups = groups[:len(groups)-1]
			}
			stack = stack[:depth-1]
		}
	}
	var objects []objectPart
	for _, child := range leaves {
		if !child.geometry.editable() || ids[child.geometry.ID] != 1 {
			continue
		}
		object := child.geometry.objectPart
		if !child.project(&object) {
			continue
		}
		attachMemberPreview(child.member, &object, runs)
		if object.Preview != nil {
			objects = append(objects, object)
		}
	}
	return objects, nil
}

func (leaf *groupPreviewLeaf) visit(path []xml.Name, node xml.StartElement, opening []byte, start int) {
	leaf.geometry.visit(path, node, opening, start)
	if leaf.member.picture {
		leaf.member.picturePreview.visit(path, node)
		leaf.member.embedID = leaf.member.picturePreview.embed
		return
	}
	leaf.member.preview.visit(path, node)
	switch previewElementPath(path) {
	case "nvSpPr/cNvSpPr":
		leaf.member.textBox = activeLock(node, "txBox")
	case "spPr/prstGeom":
		leaf.member.preset = unqualifiedAttr(node, "prst")
	case "txBody/p":
		leaf.member.paragraphs++
	case "txBody/p/r":
		leaf.member.runs++
	}
}

func (group *groupPreviewTransform) visit(path []xml.Name, node xml.StartElement) {
	if group.invalid {
		return
	}
	if samePath(path, presentationNS, "nvGrpSpPr", presentationNS, "cNvPr") {
		group.invalid = activeLock(node, "hidden")
	}
	if path[0] != (xml.Name{Space: presentationNS, Local: "grpSpPr"}) || len(path) == 1 {
		return
	}
	if path[1] != (xml.Name{Space: drawingNS, Local: "xfrm"}) {
		group.invalid = true
		return
	}
	if len(path) == 2 {
		group.invalid = group.transform || !knownPreviewAttributes(node, func(name, value string) bool {
			return name == "rot" && value == "0" || (name == "flipH" || name == "flipV") && (value == "0" || value == "false")
		})
		group.transform = true
		return
	}
	if len(path) != 3 || node.Name.Space != drawingNS {
		group.invalid = true
		return
	}
	var index int
	var names [2]string
	switch node.Name.Local {
	case "off":
		names = [2]string{"x", "y"}
	case "ext":
		index, names = 1, [2]string{"cx", "cy"}
	case "chOff":
		index, names = 2, [2]string{"x", "y"}
	case "chExt":
		index, names = 3, [2]string{"cx", "cy"}
	default:
		group.invalid = true
		return
	}
	if group.seen[index] {
		group.invalid = true
		return
	}
	for axis, name := range names {
		value, err := strconv.ParseInt(unqualifiedAttr(node, name), 10, 32)
		if err != nil || index%2 == 1 && value <= 0 {
			group.invalid = true
			return
		}
		group.coordinates[index][axis] = value
	}
	group.seen[index] = true
}

func (leaf *groupPreviewLeaf) project(object *objectPart) bool {
	x, y := float64(object.Geometry.X), float64(object.Geometry.Y)
	scaleX, scaleY := 1.0, 1.0
	for index := len(leaf.groups) - 1; index >= 0; index-- {
		group := leaf.groups[index]
		if group.invalid || !group.transform || group.seen != [4]bool{true, true, true, true} {
			return false
		}
		g := group.coordinates
		sx, sy := float64(g[1][0])/float64(g[3][0]), float64(g[1][1])/float64(g[3][1])
		scaleX, scaleY = scaleX*sx, scaleY*sy
		if scaleX < 0.125 || scaleX > 8 || scaleY < 0.125 || scaleY > 8 {
			return false
		}
		x, y = float64(g[0][0])+(x-float64(g[2][0]))*sx, float64(g[0][1])+(y-float64(g[2][1]))*sy
	}
	projected := Geometry{X: int64(math.Round(x)), Y: int64(math.Round(y)),
		CX: int64(math.Round(float64(object.Geometry.CX) * scaleX)), CY: int64(math.Round(float64(object.Geometry.CY) * scaleY))}
	if !validGeometry(projected) {
		return false
	}
	object.Geometry, object.GroupScale = projected, [2]float64{scaleX, scaleY}
	return true
}
