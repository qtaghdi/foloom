package docx

import (
	"fmt"
	"strconv"
)

// Stage edges move logical and display identities between positions. The
// transitions belong to those positions, including the terminal position;
// their IDs and connector shapes therefore stay where they were.
func (p *basicProcess) reorder(from, to int) ([]byte, []byte, error) {
	data := processPatch{raw: p.data.source}
	drawing := processPatch{raw: p.drawing.source}
	for _, pair := range [][2]int{{from, to}, {to, from}} {
		slot, source := pair[0], pair[1]
		placed, arriving := p.steps[slot], p.steps[source]
		data.attrs(placed.baseLink, map[string]string{"destId": modelID(arriving.logical)})
		data.attrs(placed.displayLink, map[string]string{"destId": modelID(arriving.display)})
		data.attrs(childNS(arriving.display, diagramNS, "prSet"), map[string]string{"presStyleIdx": strconv.Itoa(slot)})

		currentShape, arrivingShape := p.shapes[2*slot], p.shapes[2*source]
		patch := processPatch{raw: drawing.raw}
		patch.attrs(arrivingShape.geometry.offset, map[string]string{"x": strconv.Itoa(currentShape.geometry.x)})
		patch.attrs(arrivingShape.text.offset, map[string]string{"x": strconv.Itoa(currentShape.text.x)})
		raw, err := patch.bytes(arrivingShape.shape.start, arrivingShape.shape.end)
		if err != nil {
			return nil, nil, err
		}
		drawing.replace(currentShape.shape.start, currentShape.shape.end, string(raw))
	}
	dataBytes, err := data.bytes(0, len(data.raw))
	if err != nil {
		return nil, nil, err
	}
	drawingBytes, err := drawing.bytes(0, len(drawing.raw))
	if err != nil {
		return nil, nil, err
	}
	next := *p.localSmartArt
	next.data, err = parseSmartArtEditPart(dataBytes)
	if err != nil {
		return nil, nil, err
	}
	next.drawing, err = parseSmartArtEditPart(drawingBytes)
	if err != nil {
		return nil, nil, err
	}
	checked := next.process()
	if checked == nil || len(checked.steps) != len(p.steps) ||
		modelID(checked.steps[from].logical) != modelID(p.steps[to].logical) ||
		modelID(checked.steps[to].logical) != modelID(p.steps[from].logical) {
		return nil, nil, fmt.Errorf("inconsistent DOCX Basic Process after moving a step")
	}
	return dataBytes, drawingBytes, nil
}
