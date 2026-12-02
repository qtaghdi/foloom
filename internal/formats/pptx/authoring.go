package pptx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"slices"
	"strconv"
)

type SlideObjectEdit struct {
	Add    *ObjectAddition  `json:"add,omitempty" jsonschema:"Insert a native text box, rectangle, ellipse, or embedded PNG/JPEG picture"`
	Delete uint32           `json:"delete,omitempty" jsonschema:"ID of a supported object to remove"`
	Format *ObjectTextEdit  `json:"format,omitempty" jsonschema:"Object ID and direct text formatting"`
	Move   *ObjectOrderEdit `json:"move,omitempty" jsonschema:"Move a supported object one step forward or backward in the drawing order"`
}

type ObjectAddition struct {
	Kind     string     `json:"kind" jsonschema:"textBox, rectangle, ellipse, or picture"`
	Name     string     `json:"name,omitempty" jsonschema:"Optional descriptive name"`
	Text     string     `json:"text,omitempty" jsonschema:"One paragraph of plain text"`
	Geometry Geometry   `json:"geometry" jsonschema:"Object position and size in EMU"`
	Base64   string     `json:"base64,omitempty" jsonschema:"Picture only. PNG or JPEG bytes in base64 without a data URI prefix, up to 512 KiB decoded"`
	Style    *TextStyle `json:"style,omitempty" jsonschema:"Optional direct text formatting"`
}

type TextStyle struct {
	Size   int  `json:"size" jsonschema:"Whole font size in points, between 6 and 72"`
	Bold   bool `json:"bold" jsonschema:"Use bold text"`
	Italic bool `json:"italic" jsonschema:"Use italic text"`
}

type ObjectTextEdit struct {
	ID    uint32    `json:"id"`
	Style TextStyle `json:"style"`
}

type ObjectOrderEdit struct {
	ID        uint32 `json:"id"`
	Direction string `json:"direction" jsonschema:"forward or backward"`
}

type ObjectAuthoring struct {
	Kind    string     `json:"kind"`
	Style   *TextStyle `json:"style,omitempty"`
	Delete  bool       `json:"delete"`
	Forward bool       `json:"forward"`
	Back    bool       `json:"back"`
}

type canvasMember struct {
	picture        bool
	embedID        string
	span           textRun
	style          textRun
	styleValue     *TextStyle
	id             uint32
	preset         string
	textBox        bool
	blocked        bool
	paragraphs     int
	runs           int
	styles         int
	extensions     bool
	preview        *plainShapeScan
	picturePreview *pictureShapeScan
}

type authoringTree struct {
	members         []canvasMember
	ids             map[uint32]bool
	next            uint32
	insert          int
	references      bool
	layoutBlocked   bool
	hasPlaceholders bool
	hasGroups       bool
}

var shapeMemberNames = []string{"sp", "pic", "graphicFrame", "cxnSp", "grpSp", "contentPart"}

func inspectAuthoringTree(data []byte) (authoringTree, error) {
	return inspectCanvasAuthoring(data, objectTreePath)
}

func inspectCanvasAuthoring(data []byte, treePath [3]xml.Name) (authoringTree, error) {
	tree := authoringTree{next: 1, insert: -1, ids: make(map[uint32]bool)}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var stack []xml.Name
	var current *canvasMember
	var styleDepth int
	trees, tail := 0, -1
	var closedTree bool
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return authoringTree{}, err
		}
		switch element := token.(type) {
		case xml.StartElement:
			stack = append(stack, element.Name)
			if len(stack) >= 128 {
				return authoringTree{}, fmt.Errorf("슬라이드 개체 구조가 너무 깊습니다")
			}
			if element.Name.Space == presentationNS && slices.Contains([]string{"bg", "transition", "timing", "extLst", "control"}, element.Name.Local) ||
				element.Name == (xml.Name{Space: "http://schemas.openxmlformats.org/markup-compatibility/2006", Local: "AlternateContent"}) {
				tree.layoutBlocked = true
			}
			switch element.Name {
			case xml.Name{Space: presentationNS, Local: "ph"}:
				tree.hasPlaceholders = true
			case xml.Name{Space: presentationNS, Local: "cNvPr"}:
				if id := objectID(element); id > 0 {
					tree.ids[id] = true
					if id == tree.next {
						for tree.ids[tree.next] && tree.next != 0 {
							tree.next++
						}
					}
				}
			case xml.Name{Space: presentationNS, Local: "timing"}, xml.Name{Space: presentationNS, Local: "extLst"},
				xml.Name{Space: drawingNS, Local: "stCxn"}, xml.Name{Space: drawingNS, Local: "endCxn"}:
				tree.references = true
			}
			if len(stack) == 3 && slices.Equal(stack, treePath[:]) {
				trees++
				end := int(decoder.InputOffset())
				closedTree = end >= 2 && data[end-2] == '/'
			}
			if len(stack) == 4 && slices.Equal(stack[:3], treePath[:]) {
				switch {
				case element.Name == (xml.Name{Space: presentationNS, Local: "extLst"}):
					tail = start
				case element.Name.Space == presentationNS && slices.Contains(shapeMemberNames, element.Name.Local):
					tree.hasGroups = tree.hasGroups || element.Name.Local == "grpSp"
					current = &canvasMember{span: textRun{start: start}, picture: element.Name.Local == "pic",
						blocked: element.Name.Local != "sp" && element.Name.Local != "pic"}
					if element.Name.Local == "sp" {
						current.preview = newPlainShapeScan()
					} else if current.picture {
						current.picturePreview = &pictureShapeScan{}
					}
				case element.Name != (xml.Name{Space: presentationNS, Local: "nvGrpSpPr"}) &&
					element.Name != (xml.Name{Space: presentationNS, Local: "grpSpPr"}):
					// Retain the position of alternate or extension content.
					current = &canvasMember{span: textRun{start: start}, blocked: true}
				}
			}
			if current == nil || len(stack) <= 4 {
				continue
			}
			if current.preview != nil {
				current.preview.visit(stack[4:], element)
			} else if current.picturePreview != nil {
				current.picturePreview.visit(stack[4:], element)
			}
			switch {
			case samePath(stack[4:], presentationNS, "nvSpPr", presentationNS, "cNvPr"),
				samePath(stack[4:], presentationNS, "nvPicPr", presentationNS, "cNvPr"):
				current.id = objectID(element)
				for _, attribute := range element.Attr {
					if attribute.Name.Space != "" || !slices.Contains([]string{"id", "name", "descr", "title"}, attribute.Name.Local) {
						current.blocked = true
					}
				}
			case samePath(stack[4:], presentationNS, "blipFill", drawingNS, "blip"):
				for _, attribute := range element.Attr {
					if attribute.Name == (xml.Name{Space: officeRelNS, Local: "embed"}) {
						current.embedID = attribute.Value
					}
					if attribute.Name == (xml.Name{Space: officeRelNS, Local: "link"}) {
						current.blocked = true
					}
				}
			case samePath(stack[4:], presentationNS, "nvSpPr", presentationNS, "cNvSpPr"):
				current.textBox = activeLock(element, "txBox")
			case samePath(stack[4:], presentationNS, "spPr", drawingNS, "prstGeom"):
				current.preset = unqualifiedAttr(element, "prst")
			case samePath(stack[4:], presentationNS, "txBody", drawingNS, "p"):
				current.paragraphs++
			case samePath(stack[4:], presentationNS, "txBody", drawingNS, "p", drawingNS, "r"):
				current.runs++
			case samePath(stack[4:], presentationNS, "txBody", drawingNS, "p", drawingNS, "r", drawingNS, "rPr"):
				current.styles++
				current.styleValue = readDirectStyle(element)
				current.style.start = start
				styleDepth = len(stack)
			default:
				// An unknown descendant may carry references or media. Permit only
				// explicitly understood shape children for structural edits.
				if !primitiveChild(stack[4:]) && !(current.picture && pictureChild(stack[4:])) &&
					!(treePath[0].Local == "sldMaster" && masterTextFormatting(stack[4:])) {
					current.extensions = true
				}
			}
			if styleDepth > 0 && len(stack) > styleDepth {
				current.styleValue = nil
			}
		case xml.EndElement:
			if current != nil && styleDepth == len(stack) {
				current.style.end = int(decoder.InputOffset())
				styleDepth = 0
			}
			if current != nil && len(stack) == 4 {
				current.span.end = int(decoder.InputOffset())
				tree.members = append(tree.members, *current)
				current = nil
			}
			if len(stack) == 3 && slices.Equal(stack, treePath[:]) {
				if !closedTree && start+2 <= len(data) && bytes.Equal(data[start:start+2], []byte("</")) {
					tree.insert = start
					if tail >= 0 {
						tree.insert = tail
					}
				}
			}
			stack = stack[:len(stack)-1]
		}
	}
	if trees != 1 || tree.insert < 0 || tree.insert >= len(data) || data[tree.insert] != '<' {
		tree.insert = -1
	}
	return tree, nil
}

func samePath(actual []xml.Name, expected ...string) bool {
	if len(actual)*2 != len(expected) {
		return false
	}
	for i, item := range actual {
		if item.Space != expected[2*i] || item.Local != expected[2*i+1] {
			return false
		}
	}
	return true
}

func primitiveChild(path []xml.Name) bool {
	first := path[0]
	if first.Space != presentationNS {
		return false
	}
	switch first.Local {
	case "nvSpPr":
		return len(path) == 1 || samePath(path, presentationNS, "nvSpPr", presentationNS, "nvPr")
	case "spPr":
		if len(path) == 1 {
			return true
		}
		for _, local := range path[1:] {
			if local.Space != drawingNS || !slices.Contains([]string{"xfrm", "off", "ext", "noFill", "solidFill", "srgbClr", "ln", "schemeClr", "prstGeom", "avLst"}, local.Local) {
				return false
			}
		}
		return true
	case "txBody":
		return len(path) == 1 || len(path) == 2 && path[1].Space == drawingNS &&
			slices.Contains([]string{"bodyPr", "lstStyle"}, path[1].Local) ||
			samePath(path, presentationNS, "txBody", drawingNS, "p", drawingNS, "r", drawingNS, "t")
	default:
		return false
	}
}

func readDirectStyle(element xml.StartElement) *TextStyle {
	style := &TextStyle{Size: 18}
	for _, attr := range element.Attr {
		if attr.Name.Space != "" {
			if attr.Name.Space == "xmlns" || attr.Name.Local == "xmlns" {
				continue
			}
			return nil
		}
		switch attr.Name.Local {
		case "lang":
		case "sz":
			value, err := strconv.Atoi(attr.Value)
			if err != nil || value < 600 || value > 7200 || value%100 != 0 {
				return nil
			}
			style.Size = value / 100
		case "i", "b":
			flag := attr.Value == "1" || attr.Value == "true"
			if !flag && attr.Value != "0" && attr.Value != "false" {
				return nil
			}
			if attr.Name.Local == "b" {
				style.Bold = flag
			} else {
				style.Italic = flag
			}
		default:
			return nil
		}
	}
	return style
}

func (member canvasMember) kind() string {
	if member.blocked || member.extensions {
		return ""
	}
	if member.picture {
		if member.embedID != "" && member.preset == "rect" {
			return "picture"
		}
		return ""
	}
	if member.paragraphs != 1 || member.runs != 1 {
		return ""
	}
	switch {
	case member.preset == "rect" && member.textBox:
		return "textBox"
	case member.preset == "rect":
		return "rectangle"
	case member.preset == "ellipse" && !member.textBox:
		return "ellipse"
	default:
		return ""
	}
}

func (tree authoringTree) attach(objects []objectPart) {
	editable := make(map[uint32]int, len(objects))
	for pos, obj := range objects {
		editable[obj.ID] = pos
	}
	supported := func(member canvasMember) bool {
		_, present := editable[member.id]
		return present && member.kind() != ""
	}
	for i, member := range tree.members {
		if !supported(member) {
			continue
		}
		status := &ObjectAuthoring{Kind: member.kind(), Delete: !tree.references,
			Forward: i+1 < len(tree.members) && supported(tree.members[i+1]),
			Back:    i > 0 && supported(tree.members[i-1])}
		if member.styles == 1 {
			status.Style = member.styleValue
		}
		objects[editable[member.id]].Authoring = status
	}
}

func validateTextStyle(style TextStyle) bool {
	return style.Size >= 6 && style.Size <= 72
}

func textStyleXML(style TextStyle, language string) string {
	if language == "" {
		language = "ko-KR"
	}
	boolValue := func(flag bool) int {
		if flag {
			return 1
		}
		return 0
	}
	return fmt.Sprintf(`<a:rPr xmlns:a="%s" lang="%s" sz="%d" b="%d" i="%d"/>`,
		drawingNS, escapedXML(language), style.Size*100, boolValue(style.Bold), boolValue(style.Italic))
}

const basicShapeFill = `<a:solidFill><a:srgbClr val="BADFE8"/></a:solidFill><a:ln w="9525"><a:solidFill><a:srgbClr val="15465A"/></a:solidFill></a:ln>`
const transparentShapeFill = `<a:noFill/><a:ln><a:noFill/></a:ln>`

func objectAdditionXML(id uint32, addition ObjectAddition) (string, error) {
	style := TextStyle{Size: 18}
	if addition.Style != nil {
		style = *addition.Style
	}
	if id == 0 || addition.Base64 != "" || !validGeometry(addition.Geometry) || !validText(addition.Text) || !validText(addition.Name) ||
		len(addition.Name) > 512 || !validateTextStyle(style) {
		return "", fmt.Errorf("개체 이름, 위치, 크기 또는 글자 서식을 확인하세요")
	}
	preset, textBox, fill := "rect", "", basicShapeFill
	switch addition.Kind {
	case "textBox":
		textBox, fill = ` txBox="1"`, transparentShapeFill
	case "rectangle":
	case "ellipse":
		preset = "ellipse"
	default:
		return "", fmt.Errorf("텍스트 상자, 사각형 또는 타원을 선택하세요")
	}
	name := addition.Name
	if name == "" {
		name = fmt.Sprintf("%s %d", addition.Kind, id)
	}
	g := addition.Geometry
	return fmt.Sprintf(`<p:sp xmlns:p="%s" xmlns:a="%s"><p:nvSpPr><p:cNvPr id="%d" name="%s"/><p:cNvSpPr%s/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="%s"><a:avLst/></a:prstGeom>%s</p:spPr><p:txBody><a:bodyPr wrap="square"/><a:lstStyle/><a:p><a:r>%s<a:t>%s</a:t></a:r></a:p></p:txBody></p:sp>`,
		presentationNS, drawingNS, id, escapedXML(name), textBox, g.X, g.Y, g.CX, g.CY, preset, fill, textStyleXML(style, ""), escapedXML(addition.Text)), nil
}

func slideAuthoringCandidate(data []byte, slide slidePart, edit SlideObjectEdit) ([]byte, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(archive.File, func(part *zip.File) bool { return part.Name == slide.name })
	if index < 0 {
		return nil, fmt.Errorf("슬라이드의 구성 파일을 찾을 수 없습니다")
	}
	body, err := readPart(archive.File[index], 4<<20)
	if err != nil {
		return nil, err
	}
	tree, err := inspectAuthoringTree(body)
	if err != nil {
		return nil, err
	}
	if tree.insert < 0 {
		return nil, fmt.Errorf("지원하는 슬라이드 개체 구조를 찾을 수 없습니다")
	}
	selected := 0
	for _, set := range []bool{edit.Add != nil, edit.Delete != 0, edit.Format != nil, edit.Move != nil} {
		if set {
			selected++
		}
	}
	if selected != 1 {
		return nil, fmt.Errorf("개체 추가, 삭제, 서식 또는 순서 작업을 하나씩 지정하세요")
	}
	var patches []textRun
	if edit.Add != nil {
		if edit.Add.Kind == "picture" {
			return addEmbeddedPicture(archive, slide.name, body, tree, *edit.Add)
		}
		markup, err := objectAdditionXML(tree.next, *edit.Add)
		if err != nil {
			return nil, err
		}
		patches = []textRun{{start: tree.insert, end: tree.insert, text: markup, raw: true}}
	} else {
		patches, err = existingObjectPatches(body, slide, tree, edit)
		if err != nil {
			return nil, err
		}
	}
	if len(patches) == 0 {
		return nil, nil
	}
	if edit.Delete != 0 {
		index := slices.IndexFunc(tree.members, func(member canvasMember) bool { return member.id == edit.Delete })
		if index >= 0 && tree.members[index].picture {
			return deleteEmbeddedPicture(archive, slide.name, body, tree.members[index])
		}
	}
	return rewrite(data, map[string][]textRun{slide.name: patches})
}

func existingObjectPatches(body []byte, slide slidePart, tree authoringTree, edit SlideObjectEdit) ([]textRun, error) {
	id := edit.Delete
	if edit.Format != nil {
		id = edit.Format.ID
	}
	if edit.Move != nil {
		id = edit.Move.ID
	}
	position := slices.IndexFunc(tree.members, func(member canvasMember) bool { return member.id == id })
	object := slices.IndexFunc(slide.objects, func(object objectPart) bool { return object.ID == id })
	if position < 0 || object < 0 || slide.objects[object].Authoring == nil {
		return nil, fmt.Errorf("편집할 수 있는 개체를 찾을 수 없습니다")
	}
	member, status := tree.members[position], slide.objects[object].Authoring
	switch {
	case edit.Delete != 0 && status.Delete:
		return []textRun{{start: member.span.start, end: member.span.end, raw: true}}, nil
	case edit.Format != nil && status.Style != nil && validateTextStyle(edit.Format.Style):
		if *status.Style == edit.Format.Style {
			return nil, nil
		}
		decoder := xml.NewDecoder(bytes.NewReader(body[member.style.start:member.style.end]))
		// Decode the local attributes of the existing direct formatting.
		first, err := decoder.RawToken()
		if err != nil {
			return nil, err
		}
		opening, ok := first.(xml.StartElement)
		if !ok {
			return nil, fmt.Errorf("개체 글자 서식을 확인할 수 없습니다")
		}
		language := unqualifiedAttr(opening, "lang")
		return []textRun{{start: member.style.start, end: member.style.end, text: textStyleXML(edit.Format.Style, language), raw: true}}, nil
	case edit.Move != nil:
		offset := 0
		switch {
		case edit.Move.Direction == "forward" && status.Forward:
			offset = 1
		case edit.Move.Direction == "backward" && status.Back:
			offset = -1
		}
		if offset != 0 {
			peer := tree.members[position+offset].span
			return []textRun{
				{start: member.span.start, end: member.span.end, text: string(body[peer.start:peer.end]), raw: true},
				{start: peer.start, end: peer.end, text: string(body[member.span.start:member.span.end]), raw: true},
			}, nil
		}
	}
	return nil, fmt.Errorf("이 개체에서 지원하지 않는 작성 작업입니다")
}
