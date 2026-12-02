package pptx

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

type placeholderKey struct {
	kind  string
	index uint32
}

type slidePlaceholder struct {
	key  placeholderKey
	size string
}

// A relationship-only layout change is supported for plain presentation text
// placeholders. A nested, duplicate, or media target is ambiguous and stays
// out of the supported layout operation.
func readSlidePlaceholders(raw []byte, root string) ([]slidePlaceholder, bool) {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	var stack []xml.Name
	var placeholders []slidePlaceholder
	indexes := make(map[uint32]bool)
	var trees int
	var inPlaceholder, seenShapePlaceholder bool
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return placeholders, trees == 1
		}
		if err != nil {
			return nil, false
		}
		switch node := token.(type) {
		case xml.StartElement:
			stack = append(stack, node.Name)
			if inPlaceholder || len(stack) > 128 {
				return nil, false
			}
			if len(stack) == 4 {
				seenShapePlaceholder = false
			}
			if len(stack) == 3 && samePath(stack, presentationNS, root, presentationNS, "cSld", presentationNS, "spTree") {
				trees++
			}
			if node.Name != (xml.Name{Space: presentationNS, Local: "ph"}) {
				continue
			}
			inPlaceholder = true
			if seenShapePlaceholder || !samePath(stack, presentationNS, root, presentationNS, "cSld", presentationNS, "spTree",
				presentationNS, "sp", presentationNS, "nvSpPr", presentationNS, "nvPr", presentationNS, "ph") {
				return nil, false
			}
			seenShapePlaceholder = true
			decoration := root == "sldLayout" && slices.Contains([]string{"dt", "ftr", "hdr", "sldNum"}, unqualifiedAttr(node, "type"))
			placeholder, ok := supportedSlidePlaceholder(node, decoration)
			if !ok || indexes[placeholder.key.index] || len(placeholders) == 12 {
				return nil, false
			}
			indexes[placeholder.key.index] = true
			if !decoration {
				placeholders = append(placeholders, placeholder)
			}
		case xml.CharData:
			if inPlaceholder && len(bytes.TrimSpace(node)) != 0 {
				return nil, false
			}
		case xml.EndElement:
			if inPlaceholder {
				inPlaceholder = false
			}
			stack = stack[:len(stack)-1]
		}
	}
}

func supportedSlidePlaceholder(node xml.StartElement, decoration bool) (slidePlaceholder, bool) {
	kind := unqualifiedAttr(node, "type")
	if kind == "" {
		kind = "obj"
	}
	if !decoration && !slices.Contains([]string{"title", "ctrTitle", "subTitle", "body", "obj"}, kind) {
		return slidePlaceholder{}, false
	}
	seen := make(map[string]bool, len(node.Attr))
	for _, attr := range node.Attr {
		if attr.Name.Space != "" || seen[attr.Name.Local] || attr.Value == "" || !slices.Contains([]string{"type", "idx", "orient", "sz"}, attr.Name.Local) {
			return slidePlaceholder{}, false
		}
		seen[attr.Name.Local] = true
	}
	if orient := unqualifiedAttr(node, "orient"); orient != "" && orient != "horz" {
		return slidePlaceholder{}, false
	}
	size := unqualifiedAttr(node, "sz")
	if size != "" && !slices.Contains([]string{"full", "half", "quarter"}, size) {
		return slidePlaceholder{}, false
	}
	var index uint64
	if raw := unqualifiedAttr(node, "idx"); raw != "" {
		value, err := strconv.ParseUint(raw, 10, 32)
		if err != nil {
			return slidePlaceholder{}, false
		}
		index = value
	}
	return slidePlaceholder{key: placeholderKey{kind: kind, index: uint32(index)}, size: size}, true
}

func matchesSlidePlaceholders(layout registeredLayout, slide []slidePlaceholder) bool {
	for _, placeholder := range slide {
		if !slices.ContainsFunc(layout.placeholders, func(candidate slidePlaceholder) bool {
			return candidate.key == placeholder.key
		}) {
			return false
		}
	}
	return true
}

func slideWithNativePlaceholders(placeholders []slidePlaceholder) string {
	var body strings.Builder
	fmt.Fprintf(&body, `<p:sld xmlns:p="%s" xmlns:a="%s"><p:cSld><p:spTree>
<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>`, presentationNS, drawingNS)
	for i, placeholder := range placeholders {
		text := "내용"
		switch placeholder.key.kind {
		case "title", "ctrTitle":
			text = "새 슬라이드"
		case "subTitle":
			text = "부제목"
		}
		size := ""
		if placeholder.size != "" {
			size = fmt.Sprintf(` sz="%s"`, placeholder.size)
		}
		fmt.Fprintf(&body, `<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s %d"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr>
<p:nvPr><p:ph type="%s" idx="%d"%s/></p:nvPr></p:nvSpPr><p:spPr/>
<p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:r><a:rPr lang="ko-KR"/><a:t>%s</a:t></a:r></a:p></p:txBody></p:sp>`,
			i+2, placeholder.key.kind, i+1, placeholder.key.kind, placeholder.key.index, size, text)
	}
	body.WriteString(`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`)
	return body.String()
}
