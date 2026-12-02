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

type groupMoveScan struct {
	offset       [2]textRun
	childOffsets [4]int64
	id           uint32
	name         string
	layer        int
	members      int
	projected    int
	nonvisual    int
	properties   int
	identifiers  int
	protected    bool
}

type groupPreviewTransform struct {
	move        *groupMoveScan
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
	hidden   bool
}

func scanGroupedPreviews(data []byte, runs []textRun) (previews, movable []objectPart, err error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var stack []xml.Name
	var groups, rootGroups []*groupPreviewTransform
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
			return nil, nil, err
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
			if direct && parent.move != nil {
				parent.move.direct(node.Name)
			}
			atRoot := depth == 4 && slices.Equal(stack[:3], objectTreePath[:])
			if node.Name == (xml.Name{Space: presentationNS, Local: "grpSp"}) && (direct || atRoot) {
				group := &groupPreviewTransform{depth: depth, invalid: len(groups) >= maxPreviewGroupDepth}
				if atRoot {
					group.move = &groupMoveScan{layer: start}
					rootGroups = append(rootGroups, group)
				}
				groups = append(groups, group)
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
				end := int(decoder.InputOffset())
				parent.visit(stack[parent.depth:], node, data[start:end], start)
			}
		case xml.EndElement:
			depth := len(stack)
			if leaf != nil && leaf.depth == depth {
				leaf.member.span.end = int(decoder.InputOffset())
				if len(leaves) == maxGroupedPreviewLeaves {
					return nil, nil, nil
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
	var owners []*groupMoveScan
	for _, child := range leaves {
		if child.hidden || !child.geometry.editable() || ids[child.geometry.ID] != 1 {
			continue
		}
		object := child.geometry.objectPart
		if !child.project(&object) {
			continue
		}
		attachMemberPreview(child.member, &object, runs)
		objects = append(objects, object)
		move := child.groups[0].move
		if move != nil {
			x, y := object.Geometry.X, object.Geometry.Y
			if move.projected == 0 {
				move.childOffsets = [4]int64{x, x, y, y}
			} else {
				bounds := &move.childOffsets
				*bounds = [4]int64{min(bounds[0], x), max(bounds[1], x), min(bounds[2], y), max(bounds[3], y)}
			}
			move.projected++
		}
		owners = append(owners, move)
	}
	accepted := make(map[*groupMoveScan]bool)
	for _, group := range rootGroups {
		move := group.move
		if move.protected || move.id == 0 || ids[move.id] != 1 || move.identifiers != 1 ||
			move.nonvisual != 1 || move.properties != 1 || !group.valid() ||
			move.members == 0 || move.members != move.projected || move.offset[0].end == 0 {
			continue
		}
		values := group.coordinates
		out := objectPart{Object: Object{ID: move.id, Name: move.name, Kind: "group", Layer: move.layer, MoveOnly: true,
			Geometry: Geometry{X: values[0][0], Y: values[0][1], CX: values[1][0], CY: values[1][1]}},
			groupChildOffsets: move.childOffsets}
		copy(out.coordinates[:2], move.offset[:])
		movable = append(movable, out)
		accepted[move] = true
	}
	for i, move := range owners {
		object := objects[i]
		if accepted[move] {
			object.GroupID = move.id
		}
		if object.Preview != nil || object.GroupID != 0 {
			previews = append(previews, object)
		}
	}
	return previews, movable, nil
}

func (move *groupMoveScan) direct(name xml.Name) {
	if name.Space != presentationNS {
		move.protected = true
		return
	}
	switch name.Local {
	case "sp", "pic":
		move.members++
	case "nvGrpSpPr":
		move.nonvisual++
	case "grpSpPr":
		move.properties++
	default:
		move.protected = true
	}
}

func (leaf *groupPreviewLeaf) visit(path []xml.Name, node xml.StartElement, opening []byte, start int) {
	leaf.geometry.visit(path, node, opening, start)
	if len(path) == 2 && node.Name == (xml.Name{Space: presentationNS, Local: "cNvPr"}) {
		leaf.hidden = activeLock(node, "hidden")
	}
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

func (group *groupPreviewTransform) visit(path []xml.Name, node xml.StartElement, opening []byte, start int) {
	if group.invalid {
		return
	}
	if samePath(path, presentationNS, "nvGrpSpPr", presentationNS, "cNvPr") {
		group.invalid = activeLock(node, "hidden")
		if group.move != nil {
			group.move.identifiers++
			group.move.id, group.move.name = objectID(node), unqualifiedAttr(node, "name")
		}
	}
	if group.move != nil && samePath(path, presentationNS, "nvGrpSpPr", presentationNS, "cNvGrpSpPr", drawingNS, "grpSpLocks") {
		group.move.protected = group.move.protected || activeLock(node, "noMove") || activeLock(node, "noSelect")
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
	if index == 0 && group.move != nil {
		spans, _, ok := coordinateSpans(opening, start, names)
		if ok {
			group.move.offset = spans
		}
	}
}

func (group *groupPreviewTransform) valid() bool {
	return !group.invalid && group.transform && group.seen == [4]bool{true, true, true, true}
}

func (leaf *groupPreviewLeaf) project(object *objectPart) bool {
	x, y := float64(object.Geometry.X), float64(object.Geometry.Y)
	scaleX, scaleY := 1.0, 1.0
	for index := len(leaf.groups) - 1; index >= 0; index-- {
		group := leaf.groups[index]
		if !group.valid() {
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
