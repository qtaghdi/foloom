package docx

import (
	"strconv"
	"strings"
)

const (
	shapeGroupNS         = "http://schemas.microsoft.com/office/word/2010/wordprocessingGroup"
	maxShapeGroupMembers = 32
	maxShapeGroupDepth   = 4
	maxDrawingCoordinate = 27273042316900
)

type ShapeGroupPreview struct {
	Placement string                    `json:"placement"`
	Wrap      string                    `json:"wrap,omitempty"`
	Fallback  bool                      `json:"fallback,omitempty"`
	Truncated bool                      `json:"truncated,omitempty"`
	Space     *ShapeGroupBounds         `json:"childSpace,omitempty"`
	Members   []ShapeGroupMemberPreview `json:"members"`
}

type ShapeGroupBounds struct {
	X      int64 `json:"x"`
	Y      int64 `json:"y"`
	Width  int64 `json:"width"`
	Height int64 `json:"height"`
}

type ShapeGroupMemberPreview struct {
	Kind   string            `json:"kind"`
	Name   string            `json:"name,omitempty"`
	Text   string            `json:"text,omitempty"`
	Depth  int               `json:"depth"`
	Bounds *ShapeGroupBounds `json:"bounds,omitempty"`
	Space  *ShapeGroupBounds `json:"childSpace,omitempty"`
}

func shapeGroupDrawing(drawing *node) (*node, *node) {
	if drawing == nil || !drawing.is("drawing") {
		return nil, nil
	}
	container := singlePayload(drawing)
	if container == nil || container.name.Space != drawingWordNS ||
		container.name.Local != "inline" && container.name.Local != "anchor" {
		return nil, nil
	}
	graphic := uniqueChildNS(uniqueChildNS(container, drawingNS, "graphic"), drawingNS, "graphicData")
	if attribute(graphic, "", "uri") != shapeGroupNS {
		return nil, nil
	}
	group := singlePayload(graphic)
	if group == nil || group.name.Space != shapeGroupNS || group.name.Local != "wgp" {
		return nil, nil
	}
	return container, group
}

func shapeGroupObject(n *node) *ObjectInfo {
	payload := n
	if n.is("r") {
		payload = nil
		for _, child := range n.children {
			if child.is("rPr") {
				continue
			}
			if payload != nil {
				return nil
			}
			payload = child
		}
	}
	container, group := shapeGroupDrawing(payload)
	var fallback bool
	if group == nil && payload != nil && payload.name.Space == markupCompatNS && payload.name.Local == "AlternateContent" {
		fallback = uniqueChildNS(payload, markupCompatNS, "Fallback") != nil
		for _, choice := range payload.children {
			if choice.name.Space != markupCompatNS || choice.name.Local != "Choice" {
				continue
			}
			requires := strings.Fields(attribute(choice, "", "Requires"))
			if len(requires) != 1 || namespaceForPrefix(choice, requires[0]) != shapeGroupNS {
				continue
			}
			drawing := singlePayload(choice)
			if drawing != nil && drawing.is("r") {
				drawing = singlePayload(drawing)
			}
			container, group = shapeGroupDrawing(drawing)
			if group != nil {
				break
			}
		}
	}
	if group == nil {
		return nil
	}
	out := &ShapeGroupPreview{
		Placement: container.name.Local,
		Fallback:  fallback,
		Space:     groupBounds(groupTransform(group), "chOff", "chExt"),
		Members:   []ShapeGroupMemberPreview{},
	}
	if out.Placement == "anchor" {
		for _, wrap := range []string{"wrapNone", "wrapSquare", "wrapTight", "wrapThrough", "wrapTopAndBottom"} {
			if uniqueChildNS(container, drawingWordNS, wrap) != nil {
				if out.Wrap != "" {
					out.Wrap = ""
					break
				}
				out.Wrap = wrap
			}
		}
	}
	out.addMembers(group, 0)
	return &ObjectInfo{Kind: "shape", ShapeGroup: out}
}

func groupTransform(group *node) *node {
	return uniqueChildNS(uniqueChildNS(group, shapeGroupNS, "grpSpPr"), drawingNS, "xfrm")
}

func groupBounds(transform *node, offsetName, extentName string) *ShapeGroupBounds {
	offset := uniqueChildNS(transform, drawingNS, offsetName)
	extent := uniqueChildNS(transform, drawingNS, extentName)
	x, xErr := strconv.ParseInt(attribute(offset, "", "x"), 10, 64)
	y, yErr := strconv.ParseInt(attribute(offset, "", "y"), 10, 64)
	width, widthErr := strconv.ParseInt(attribute(extent, "", "cx"), 10, 64)
	height, heightErr := strconv.ParseInt(attribute(extent, "", "cy"), 10, 64)
	if xErr != nil || yErr != nil || widthErr != nil || heightErr != nil ||
		x < -maxDrawingCoordinate || x > maxDrawingCoordinate || y < -maxDrawingCoordinate || y > maxDrawingCoordinate ||
		width < 0 || width > maxDrawingCoordinate || height < 0 || height > maxDrawingCoordinate {
		return nil
	}
	return &ShapeGroupBounds{X: x, Y: y, Width: width, Height: height}
}

func (out *ShapeGroupPreview) addMembers(group *node, depth int) {
	for _, child := range group.children {
		var member ShapeGroupMemberPreview
		var transform, name *node
		switch {
		case child.name.Space == shapeGroupNS && child.name.Local == "grpSp":
			member.Kind = "group"
			transform = groupTransform(child)
			member.Space = groupBounds(transform, "chOff", "chExt")
			name = uniqueChildNS(child, shapeGroupNS, "cNvPr")
		case child.name.Space == shapeWordNS && child.name.Local == "wsp":
			member.Kind = "shape"
			name = uniqueChildNS(child, shapeWordNS, "cNvPr")
			properties := uniqueChildNS(child, shapeWordNS, "spPr")
			transform = uniqueChildNS(properties, drawingNS, "xfrm")
			switch attribute(uniqueChildNS(properties, drawingNS, "prstGeom"), "", "prst") {
			case "rect":
				member.Kind = "rectangle"
			case "line":
				member.Kind = "line"
			}
			if story := uniqueChildNS(uniqueChildNS(child, shapeWordNS, "txbx"), wordNS, "txbxContent"); story != nil {
				member.Kind = "textbox"
				member.Text = reviewText(textContent(story), 256)
			}
		case child.name.Space == pictureNS && child.name.Local == "pic":
			member.Kind = "picture"
			name = uniqueChildNS(uniqueChildNS(child, pictureNS, "nvPicPr"), pictureNS, "cNvPr")
			transform = uniqueChildNS(uniqueChildNS(child, pictureNS, "spPr"), drawingNS, "xfrm")
		case child.name.Space == shapeGroupNS && child.name.Local == "graphicFrame":
			member.Kind = "graphic"
			name = uniqueChildNS(child, shapeGroupNS, "cNvPr")
			transform = uniqueChildNS(child, shapeGroupNS, "xfrm")
		case child.name.Space == "http://schemas.microsoft.com/office/word/2010/wordml" && child.name.Local == "contentPart":
			member.Kind = "content"
		default:
			continue
		}
		if depth > maxShapeGroupDepth || len(out.Members) == maxShapeGroupMembers {
			out.Truncated = true
			return
		}
		member.Depth = depth
		member.Name = reviewText(attribute(name, "", "name"), 160)
		member.Bounds = groupBounds(transform, "off", "ext")
		out.Members = append(out.Members, member)
		if member.Kind == "group" {
			out.addMembers(child, depth+1)
		}
	}
}
