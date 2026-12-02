package docx

import (
	"crypto/rand"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

func newProcessID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("{%X-%X-%X-%X-%X}", id[:4], id[4:6], id[6:8], id[8:10], id[10:]), nil
}

type processPatch struct {
	raw   []byte
	edits []replacement
	err   error
}

func (p *processPatch) replace(from, to int, data string) {
	p.edits = append(p.edits, replacement{from, to, []byte(data)})
}

func (p *processPatch) remove(n *node) {
	if n != nil {
		p.replace(n.start, n.end, "")
	}
}

func (p *processPatch) attrs(n *node, attrs map[string]string) {
	if p.err != nil {
		return
	}
	opening, err := patchOpeningAttributes(string(p.raw[n.start:n.inner]), "", attrs, nil)
	if err != nil {
		p.err = err
		return
	}
	if n.inner == n.end {
		opening = strings.TrimSuffix(opening, ">") + "/>"
	}
	p.replace(n.start, n.inner, opening)
}

func (p *processPatch) value(n *node, value string) {
	p.replace(n.inner, n.endStart, escapeText(value))
}

func (p *processPatch) bytes(start, end int) ([]byte, error) {
	if p.err != nil {
		return nil, p.err
	}
	sort.Slice(p.edits, func(i, j int) bool { return p.edits[i].start < p.edits[j].start })
	cursor := start
	out := make([]byte, 0, end-start)
	for _, edit := range p.edits {
		if edit.start < cursor || edit.end < edit.start || edit.end > end {
			return nil, fmt.Errorf("overlapping DOCX Basic Process updates")
		}
		out = append(out, p.raw[cursor:edit.start]...)
		out = append(out, edit.data...)
		cursor = edit.end
	}
	return append(out, p.raw[cursor:end]...), nil
}

func (p *basicProcess) resize(edit *SmartArtStructureEdit) ([]byte, []byte, error) {
	data := processPatch{raw: p.data.source}
	count := len(p.steps)
	shapeCount := len(p.shapes)
	var newShapeIDs []string
	switch edit.Action {
	case "append":
		var err error
		newShapeIDs, err = p.appendStep(&data, edit.Label)
		if err != nil {
			return nil, nil, err
		}
		count++
	case "delete_last":
		p.deleteTerminalStep(&data)
		shapeCount -= 2
		count--
	}
	for i, step := range p.steps[:min(count, len(p.steps))] {
		data.attrs(childNS(step.display, diagramNS, "prSet"), map[string]string{"presStyleCnt": strconv.Itoa(count)})
		if i < count-1 && step.arrow != nil {
			for _, point := range []*node{step.arrow, step.arrowText} {
				data.attrs(childNS(point, diagramNS, "prSet"), map[string]string{"presStyleCnt": strconv.Itoa(count - 1)})
			}
		}
	}
	newData, err := data.bytes(0, len(data.raw))
	if err != nil {
		return nil, nil, err
	}
	newDrawing, err := p.resizeDrawing(count, shapeCount, newShapeIDs, edit.Label)
	if err != nil {
		return nil, nil, err
	}
	checked := *p.localSmartArt
	checked.data, err = parseSmartArtEditPart(newData)
	if err != nil {
		return nil, nil, err
	}
	checked.drawing, err = parseSmartArtEditPart(newDrawing)
	if err != nil {
		return nil, nil, err
	}
	if verified := checked.process(); verified == nil || len(verified.steps) != count {
		return nil, nil, fmt.Errorf("inconsistent DOCX Basic Process after edit")
	}
	return newData, newDrawing, nil
}

func (p *basicProcess) deleteTerminalStep(data *processPatch) {
	last, prior := p.steps[len(p.steps)-1], p.steps[len(p.steps)-2]
	remove := map[string]bool{}
	for _, n := range []*node{last.logical, last.parent, last.sibling, last.display, prior.arrow, prior.arrowText} {
		remove[modelID(n)] = true
		data.remove(n)
	}
	data.remove(childNS(prior.sibling, diagramNS, "t"))
	for _, conn := range p.connections.children {
		if remove[attribute(conn, "", "srcId")] || remove[attribute(conn, "", "destId")] {
			data.remove(conn)
		}
	}
}

func (p *basicProcess) appendStep(data *processPatch, text string) ([]string, error) {
	var ids [13]string
	for i := range ids {
		id, err := newProcessID()
		if err != nil {
			return nil, err
		}
		ids[i] = id
	}
	count := len(p.steps)
	last, prior := p.steps[count-1], p.steps[count-2]
	item, parent, sibling, display, arrow, arrowText, baseLink := ids[0], ids[1], ids[2], ids[3], ids[4], ids[5], ids[6]
	var added strings.Builder
	for i, n := range []*node{last.logical, last.parent, last.sibling, last.display, prior.arrow, prior.arrowText} {
		clone := processPatch{raw: data.raw}
		attrs := map[string]string{"modelId": ids[i]}
		if i == 1 || i == 2 {
			attrs["cxnId"] = baseLink
		}
		clone.attrs(n, attrs)
		if i == 0 {
			clone.value(last.label.semantic, text)
		}
		if i >= 3 {
			owner, index, total := modelID(last.sibling), count-1, count
			if i == 3 {
				owner, index, total = item, count, count+1
			}
			clone.attrs(childNS(n, diagramNS, "prSet"), map[string]string{
				"presAssocID": owner, "presStyleIdx": strconv.Itoa(index), "presStyleCnt": strconv.Itoa(total),
			})
		}
		chunk, err := clone.bytes(n.start, n.end)
		if err != nil {
			return nil, err
		}
		added.Write(chunk)
	}
	data.replace(p.points.endStart, p.points.endStart, added.String())
	if priorText := childNS(prior.sibling, diagramNS, "t"); priorText != nil {
		data.replace(last.sibling.endStart, last.sibling.endStart, string(data.raw[priorText.start:priorText.end]))
	}
	edges := []processEdge{
		{"presOf", item, display, 0}, {"presParOf", p.presentationRoot, display, count * 2},
		{"presOf", modelID(last.sibling), arrow, 0}, {"presOf", modelID(last.sibling), arrowText, 1},
		{"presParOf", p.presentationRoot, arrow, count*2 - 1}, {"presParOf", arrow, arrowText, 0},
	}
	added.Reset()
	fmt.Fprintf(&added, `<fpc:cxn xmlns:fpc="%s" modelId="%s" srcId="%s" destId="%s" srcOrd="%d" destOrd="0" parTransId="%s" sibTransId="%s"/>`,
		diagramNS, baseLink, p.doc, item, count, parent, sibling)
	for i, edge := range edges {
		fmt.Fprintf(&added, `<fpc:cxn xmlns:fpc="%s" modelId="%s" type="%s" srcId="%s" destId="%s" srcOrd="%d" destOrd="0" presId="%s"/>`,
			diagramNS, ids[7+i], edge.kind, edge.source, edge.destination, edge.position, p.layoutID)
	}
	data.replace(p.connections.endStart, p.connections.endStart, added.String())
	return []string{arrow, display}, nil
}

type processReflow struct {
	origin, advance, scale float64
}

func (p *basicProcess) reflow(count int) processReflow {
	origin := float64(p.shapes[0].geometry.x)
	advance := float64(p.shapes[len(p.shapes)-1].geometry.x-p.shapes[0].geometry.x) / float64(len(p.steps)-1)
	width := float64(p.shapes[0].geometry.width)
	scale := (advance*float64(len(p.steps)-1) + width) / (advance*float64(count-1) + width)
	return processReflow{origin, advance, scale}
}

func (r processReflow) transform(part processTransform, slotDelta int) processTransform {
	part.x = int(math.Round(r.origin + (float64(part.x)-r.origin+r.advance*float64(slotDelta))*r.scale))
	part.width = int(math.Round(float64(part.width) * r.scale))
	return part
}

func (p *basicProcess) processBoxFits(outer, inner processTransform) bool {
	return outer.x >= 0 && outer.y >= 0 && outer.width > 0 && outer.height > 0 &&
		outer.x+outer.width <= p.frameWidth && outer.y+outer.height <= p.frameHeight &&
		inner.x >= 0 && inner.y >= 0 && inner.width > 0 && inner.height > 0 &&
		inner.x+inner.width <= p.frameWidth && inner.y+inner.height <= p.frameHeight &&
		inner.x >= outer.x-1 && inner.y >= outer.y-1 &&
		inner.x+inner.width <= outer.x+outer.width+1 && inner.y+inner.height <= outer.y+outer.height+1
}

func (p *basicProcess) canResize(count int) bool {
	if count < minProcessSteps || count > maxProcessSteps || (count != len(p.steps)-1 && count != len(p.steps)+1) {
		return false
	}
	reflow := p.reflow(count)
	shapes := make([]processShape, 0, 2*count-1)
	for index := 0; index < 2*count-1; index++ {
		source, slotDelta := index, 0
		if index >= len(p.shapes) {
			source, slotDelta = index-2, 1
		}
		shape := p.shapes[source]
		shape.geometry, shape.text = reflow.transform(shape.geometry, slotDelta), reflow.transform(shape.text, slotDelta)
		if !p.processBoxFits(shape.geometry, shape.text) {
			return false
		}
		shapes = append(shapes, shape)
	}
	return regularProcessDrawing(shapes)
}

func (p *basicProcess) resizeDrawing(count, shapeCount int, newIDs []string, label string) ([]byte, error) {
	raw := p.drawing.source
	draw := processPatch{raw: raw}
	reflow := p.reflow(count)
	geometry := func(patch *processPatch, shape processShape, slotDelta int) {
		for _, old := range []processTransform{shape.geometry, shape.text} {
			part := reflow.transform(old, slotDelta)
			patch.attrs(part.offset, map[string]string{"x": strconv.Itoa(part.x)})
			patch.attrs(part.extent, map[string]string{"cx": strconv.Itoa(part.width)})
		}
		if p.layoutID == foloomProcessLayout {
			p.resizeAuthoredCacheFont(patch, shape, reflow.transform(shape.geometry, slotDelta).width)
		}
	}
	for i, shape := range p.shapes {
		if i < shapeCount {
			geometry(&draw, shape, 0)
		} else {
			draw.remove(shape.shape)
		}
	}
	if len(newIDs) != 0 {
		var appended strings.Builder
		for i, id := range newIDs {
			shape := p.shapes[len(p.shapes)-2+i]
			clone := processPatch{raw: raw}
			clone.attrs(shape.shape, map[string]string{"modelId": id})
			geometry(&clone, shape, 1)
			if i == 1 {
				clone.value(p.steps[len(p.steps)-1].label.cached, label)
			}
			chunk, err := clone.bytes(shape.shape.start, shape.shape.end)
			if err != nil {
				return nil, err
			}
			appended.Write(chunk)
		}
		draw.replace(p.group.endStart, p.group.endStart, appended.String())
	}
	return draw.bytes(0, len(raw))
}

func (p *basicProcess) resizeAuthoredCacheFont(patch *processPatch, shape processShape, width int) {
	para := childNS(childNS(shape.shape, smartArtDrawingNS, "txBody"), drawingNS, "p")
	fonts := []*node{childNS(childNS(para, drawingNS, "r"), drawingNS, "rPr"), childNS(para, drawingNS, "endParaRPr")}
	unscaled := processScale{from: p.frameWidth, to: processInsertWidth}
	scaled := processScale{from: processInsertWidth, to: p.frameWidth}
	previous := strconv.Itoa(scaled.length(processAuthorFont(unscaled.length(shape.geometry.width))))
	next := strconv.Itoa(scaled.length(processAuthorFont(unscaled.length(width))))
	if previous == next {
		return
	}
	for _, font := range fonts {
		fill := childNS(childNS(font, drawingNS, "solidFill"), drawingNS, "srgbClr")
		if attribute(font, "", "sz") == previous && attribute(fill, "", "val") == processLabelColor {
			patch.attrs(font, map[string]string{"sz": next})
		}
	}
}
