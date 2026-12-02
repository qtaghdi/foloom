package docx

import (
	"fmt"
	"slices"
	"strconv"
)

type SmartArtFrame struct {
	WidthEMU  int `json:"widthEmu"`
	HeightEMU int `json:"heightEmu"`
}

type processScale struct {
	from, to int
}

func (s processScale) length(value int) int {
	product := int64(value) * int64(s.to)
	if product < 0 {
		return -int((-product + int64(s.from)/2) / int64(s.from))
	}
	return int((product + int64(s.from)/2) / int64(s.from))
}

func (s processScale) apply(patch *processPatch, n *node, fields ...string) {
	if n == nil || patch.err != nil {
		return
	}
	attrs := map[string]string{}
	for _, attr := range n.attrs {
		name := attr.Name.Local
		if attr.Name.Space != "" || !slices.Contains(fields, name) {
			continue
		}
		minimum, maximum := 0, maxImageExtent
		switch name {
		case "indent", "l", "t", "r", "b":
			minimum = -maxImageExtent
		case "sz":
			minimum, maximum = 100, 400000
		}
		value := previewNumber(attr.Value, minimum, maximum)
		if value == nil {
			patch.err = fmt.Errorf("unsupported DOCX SmartArt size attribute")
			return
		}
		result := s.length(*value)
		if result < minimum || result > maximum {
			patch.err = fmt.Errorf("DOCX SmartArt size attribute is out of range")
			return
		}
		if result != *value {
			attrs[name] = strconv.Itoa(result)
		}
	}
	if len(attrs) != 0 {
		patch.attrs(n, attrs)
	}
}

func scalableProcessDrawing(process *basicProcess) bool {
	for _, shape := range process.shapes {
		body := uniqueChildNS(shape.shape, smartArtDrawingNS, "txBody")
		if diagramPointText(shape.shape) == "" {
			continue
		}
		para := uniqueChildNS(body, drawingNS, "p")
		font := uniqueChildNS(uniqueChildNS(para, drawingNS, "r"), drawingNS, "rPr")
		if previewNumber(attribute(font, "", "sz"), 100, 400000) == nil {
			// A theme-derived font size cannot be scaled in the existing cache.
			return false
		}
	}
	return true
}

func (p *documentPackage) resizeSmartArtPlacement(t target, width int, parts map[string][]byte) (replacement, error) {
	process := p.localBasicProcess(t).process()
	if !p.deletableSmartArtPlacement(t, process) || !scalableProcessDrawing(process) {
		return replacement{}, fmt.Errorf("protected or unsupported DOCX SmartArt resize")
	}
	if width < 12700 || width > maxImageExtent || width == process.frameWidth {
		return replacement{}, fmt.Errorf("invalid DOCX SmartArt width")
	}
	scale := processScale{from: process.frameWidth, to: width}
	height := scale.length(process.frameHeight)
	if height < 12700 || height > maxImageExtent {
		return replacement{}, fmt.Errorf("invalid DOCX SmartArt height")
	}

	drawing := processPatch{raw: process.drawing.source}
	for _, shape := range process.shapes {
		for _, box := range []processTransform{shape.geometry, shape.text} {
			scale.apply(&drawing, box.offset, "x", "y")
			scale.apply(&drawing, box.extent, "cx", "cy")
		}
		walkSmartArtNodes(shape.shape, func(n *node) {
			if n.name.Space != drawingNS {
				return
			}
			switch n.name.Local {
			case "rPr", "endParaRPr":
				scale.apply(&drawing, n, "sz", "kern")
			case "bodyPr":
				scale.apply(&drawing, n, "lIns", "rIns", "tIns", "bIns", "spcCol")
			case "pPr":
				scale.apply(&drawing, n, "defTabSz", "indent", "marL")
			case "ln":
				scale.apply(&drawing, n, "w")
			}
		})
	}
	updatedDrawing, err := drawing.bytes(0, len(drawing.raw))
	if err != nil {
		return replacement{}, err
	}
	candidate := *process.localSmartArt
	candidate.drawing, err = parseXML(updatedDrawing)
	if err != nil {
		return replacement{}, err
	}
	// Only the extent is used in the drawing invariants. The actual frame and
	// namespaces are patched in their original document context below.
	candidate.frame, err = parseXML([]byte(fmt.Sprintf(
		`<wp:inline xmlns:wp="%s"><wp:extent cx="%d" cy="%d"/></wp:inline>`, drawingWordNS, width, height)))
	if err != nil || candidate.process() == nil {
		return replacement{}, fmt.Errorf("resized DOCX SmartArt cache is inconsistent")
	}

	frame := processPatch{raw: p.document}
	frame.attrs(uniqueChildNS(process.frame, drawingWordNS, "extent"), map[string]string{"cx": strconv.Itoa(width), "cy": strconv.Itoa(height)})
	scale.apply(&frame, uniqueChildNS(process.frame, drawingWordNS, "effectExtent"), "l", "t", "r", "b")
	raw, err := frame.bytes(process.frame.start, process.frame.end)
	if err != nil {
		return replacement{}, err
	}
	parts[process.drawingPart] = updatedDrawing
	return replacement{start: process.frame.start, end: process.frame.end, data: raw}, nil
}
