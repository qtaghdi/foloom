package pptx

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Geometry uses English Metric Units, as stored by the object's DrawingML transform.
type Geometry struct {
	X  int64 `json:"x"`
	Y  int64 `json:"y"`
	CX int64 `json:"cx"`
	CY int64 `json:"cy"`
}

type Object struct {
	ID           uint32           `json:"id"`
	Name         string           `json:"name"`
	Kind         string           `json:"kind"`
	Layer        int              `json:"layer,omitempty"`
	GroupID      uint32           `json:"groupId,omitempty"`
	GroupScale   [2]float64       `json:"groupScale,omitzero"`
	Geometry     Geometry         `json:"geometry"`
	MoveOnly     bool             `json:"moveOnly,omitempty"`
	AspectLocked bool             `json:"aspectLocked"`
	Authoring    *ObjectAuthoring `json:"authoring,omitempty"`
	Preview      *ObjectPreview   `json:"preview,omitempty"`
}

type objectPart struct {
	Object
	coordinates         [4]textRun
	groupChildOffsets   [4]int64
	pictureRelationship string
}

type objectScan struct {
	objectPart
	properties      string
	nonvisualCount  int
	propertiesCount int
	metadata        int
	transforms      int
	blocked         bool
}

func scanSlideObjects(data []byte) ([]objectPart, error) {
	return scanCanvasObjects(data, objectTreePath)
}

func scanCanvasObjects(data []byte, treePath [3]xml.Name) ([]objectPart, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var stack []xml.Name
	var objects []objectPart
	var current *objectScan
	identifiers := make(map[uint32]int)
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch item := token.(type) {
		case xml.StartElement:
			if len(stack) >= 128 {
				return nil, fmt.Errorf("슬라이드 개체 구조가 너무 깊습니다")
			}
			stack = append(stack, item.Name)
			if len(stack) == 4 && slices.Equal(stack[:3], treePath[:]) && item.Name.Space == presentationNS {
				switch item.Name.Local {
				case "sp":
					current = &objectScan{properties: "nvSpPr"}
					current.Kind = "shape"
				case "pic":
					current = &objectScan{properties: "nvPicPr"}
					current.Kind = "picture"
				}
			}
			if item.Name == (xml.Name{Space: presentationNS, Local: "cNvPr"}) {
				if id := objectID(item); id != 0 {
					identifiers[id]++
				}
			}
			if current != nil && len(stack) > 4 {
				end := int(decoder.InputOffset())
				current.visit(stack[4:], item, data[start:end], start)
			}
		case xml.EndElement:
			if len(stack) == 4 && current != nil {
				if current.editable() {
					objects = append(objects, current.objectPart)
				}
				current = nil
			}
			stack = stack[:len(stack)-1]
		}
	}
	// Include identifiers of unsupported objects when deciding whether another ID is ambiguous.
	return slices.DeleteFunc(objects, func(obj objectPart) bool { return identifiers[obj.ID] != 1 }), nil
}

var objectTreePath = [...]xml.Name{
	{Space: presentationNS, Local: "sld"},
	{Space: presentationNS, Local: "cSld"},
	{Space: presentationNS, Local: "spTree"},
}

func (object *objectScan) visit(path []xml.Name, item xml.StartElement, opening []byte, start int) {
	presentationProperties := xml.Name{Space: presentationNS, Local: object.properties}
	switch path[0] {
	case presentationProperties:
		if len(path) == 1 {
			object.nonvisualCount++
		} else {
			object.visitProperties(path[1:], item)
		}
	case xml.Name{Space: presentationNS, Local: "spPr"}:
		if len(path) == 1 {
			object.propertiesCount++
			return
		}
		if path[1] != (xml.Name{Space: drawingNS, Local: "xfrm"}) {
			return
		}
		switch len(path) {
		case 2:
			object.transforms++
		case 3:
			object.visitCoordinate(item, opening, start)
		}
	}
}

func (object *objectScan) visitProperties(path []xml.Name, item xml.StartElement) {
	switch {
	case len(path) == 1 && item.Name == (xml.Name{Space: presentationNS, Local: "cNvPr"}):
		object.metadata++
		object.ID = objectID(item)
		object.Name = unqualifiedAttr(item, "name")
	case len(path) == 2 && path[0] == (xml.Name{Space: presentationNS, Local: "nvPr"}) &&
		item.Name == (xml.Name{Space: presentationNS, Local: "ph"}):
		// Placeholders can inherit transforms and constraints from a layout or master.
		object.blocked = true
	case len(path) == 2 && isObjectLock(path[0], item.Name):
		object.blocked = object.blocked || activeLock(item, "noMove") || activeLock(item, "noResize") || activeLock(item, "noSelect")
		object.AspectLocked = object.AspectLocked || activeLock(item, "noChangeAspect")
	}
}

func isObjectLock(parent, name xml.Name) bool {
	if parent.Space != presentationNS || name.Space != drawingNS {
		return false
	}
	return parent.Local == "cNvSpPr" && name.Local == "spLocks" ||
		parent.Local == "cNvPicPr" && name.Local == "picLocks"
}

func activeLock(item xml.StartElement, name string) bool {
	switch unqualifiedAttr(item, name) {
	case "", "0", "false":
		return false
	default:
		return true
	}
}

func objectID(item xml.StartElement) uint32 {
	raw := unqualifiedAttr(item, "id")
	id, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 32)
	if err != nil {
		return 0
	}
	return uint32(id)
}

func unqualifiedAttr(item xml.StartElement, name string) string {
	for _, attr := range item.Attr {
		if attr.Name == (xml.Name{Local: name}) {
			return attr.Value
		}
	}
	return ""
}

func (object *objectScan) visitCoordinate(item xml.StartElement, opening []byte, start int) {
	if item.Name.Space != drawingNS {
		return
	}
	var index int
	var names [2]string
	switch item.Name.Local {
	case "off":
		names = [2]string{"x", "y"}
	case "ext":
		index = 2
		names = [2]string{"cx", "cy"}
	default:
		return
	}
	if object.coordinates[index].end != 0 {
		object.blocked = true
		return
	}
	spans, values, ok := coordinateSpans(opening, start, names)
	if !ok {
		object.blocked = true
		return
	}
	copy(object.coordinates[index:index+2], spans[:])
	if index == 0 {
		object.Geometry.X, object.Geometry.Y = values[0], values[1]
	} else {
		object.Geometry.CX, object.Geometry.CY = values[0], values[1]
	}
}

// The decoder has already parsed the XML token. Walk its raw quoted attributes to
// retain byte offsets without touching spacing, quotes, namespaces, or other values.
func coordinateSpans(opening []byte, start int, names [2]string) ([2]textRun, [2]int64, bool) {
	var spans [2]textRun
	var values [2]int64
	index := 1
	for index < len(opening) && !attributeDelimiter(opening[index]) {
		index++
	}
	for index < len(opening) {
		index = skipXMLSpace(opening, index)
		if index == len(opening) || opening[index] == '/' || opening[index] == '>' {
			break
		}
		nameStart := index
		for index < len(opening) && !attributeDelimiter(opening[index]) {
			index++
		}
		name := string(opening[nameStart:index])
		index = skipXMLSpace(opening, index)
		if index >= len(opening) || opening[index] != '=' {
			return spans, values, false
		}
		index = skipXMLSpace(opening, index+1)
		if index >= len(opening) || (opening[index] != '\'' && opening[index] != '"') {
			return spans, values, false
		}
		valueStart := index + 1
		length := bytes.IndexByte(opening[valueStart:], opening[index])
		if length < 0 {
			return spans, values, false
		}
		valueEnd := valueStart + length
		if slot := slices.Index(names[:], name); slot >= 0 {
			if spans[slot].end != 0 {
				return spans, values, false
			}
			value, err := strconv.ParseInt(strings.TrimSpace(string(opening[valueStart:valueEnd])), 10, 32)
			if err != nil {
				return spans, values, false
			}
			spans[slot] = textRun{start: start + valueStart, end: start + valueEnd}
			values[slot] = value
		}
		index = valueEnd + 1
	}
	return spans, values, spans[0].end != 0 && spans[1].end != 0
}

func attributeDelimiter(character byte) bool {
	return character == '=' || character == '>' || character == '/' || isXMLSpace(character)
}

func skipXMLSpace(data []byte, index int) int {
	for index < len(data) && isXMLSpace(data[index]) {
		index++
	}
	return index
}

func isXMLSpace(character byte) bool {
	return character == ' ' || character == '\t' || character == '\r' || character == '\n'
}

func (object *objectScan) editable() bool {
	return !object.blocked && object.ID != 0 && object.metadata == 1 && object.transforms == 1 &&
		object.nonvisualCount == 1 && object.propertiesCount == 1 &&
		object.coordinates[0].end != 0 && object.coordinates[2].end != 0 && validGeometry(object.Geometry)
}

func validGeometry(value Geometry) bool {
	return value.X >= math.MinInt32 && value.X <= math.MaxInt32 &&
		value.Y >= math.MinInt32 && value.Y <= math.MaxInt32 &&
		value.CX > 0 && value.CX <= math.MaxInt32 &&
		value.CY > 0 && value.CY <= math.MaxInt32
}

func geometryEdits(object objectPart, next Geometry) ([]textRun, error) {
	if !validGeometry(next) {
		return nil, fmt.Errorf("위치와 크기의 EMU 범위를 확인하세요. 너비와 높이는 양수여야 합니다")
	}
	current := object.Geometry
	if object.MoveOnly {
		if current.CX != next.CX || current.CY != next.CY {
			return nil, fmt.Errorf("그룹은 위치만 변경할 수 있습니다")
		}
		bounds := object.groupChildOffsets
		dx, dy := next.X-current.X, next.Y-current.Y
		if bounds[0]+dx < math.MinInt32 || bounds[1]+dx > math.MaxInt32 ||
			bounds[2]+dy < math.MinInt32 || bounds[3]+dy > math.MaxInt32 {
			return nil, fmt.Errorf("그룹 구성 개체의 위치가 허용 범위를 벗어납니다")
		}
	}
	if object.AspectLocked && current.CX*next.CY != current.CY*next.CX {
		return nil, fmt.Errorf("가로세로 비율이 잠긴 개체는 비율을 유지해야 합니다")
	}
	before := [4]int64{current.X, current.Y, current.CX, current.CY}
	after := [4]int64{next.X, next.Y, next.CX, next.CY}
	var edits []textRun
	for i, value := range after {
		if value != before[i] {
			edit := object.coordinates[i]
			edit.text = strconv.FormatInt(value, 10)
			edits = append(edits, edit)
		}
	}
	return edits, nil
}
