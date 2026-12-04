package docx

import (
	"path"
	"sort"
	"strconv"
	"strings"
)

const (
	diagramNS              = "http://schemas.openxmlformats.org/drawingml/2006/diagram"
	diagramDataContentType = "application/vnd.openxmlformats-officedocument.drawingml.diagramData+xml"
	maxSmartArtItems       = 32
	maxSmartArtItemBytes   = 256
	maxSmartArtPreviews    = 64
	maxSmartArtGraphPoints = 256
	maxSmartArtPartBytes   = 1 << 20
)

type SmartArtProcessPreview struct {
	Append     bool `json:"append"`
	DeleteLast bool `json:"deleteLast"`
	MoveStep   bool `json:"moveStep,omitempty"`
}

type SmartArtPreview struct {
	LabelLimit    int                     `json:"labelLimit,omitempty"`
	ProcessEdit   *SmartArtProcessPreview `json:"processEdit,omitempty"`
	Items         []string                `json:"items"`
	Parents       []int                   `json:"parents,omitempty"`
	EditableItems []int                   `json:"editableItems,omitempty"`
	Truncated     bool                    `json:"truncated,omitempty"`
}

func diagramDataID(run *node) string {
	container := singlePayload(run.child("drawing"))
	if container == nil || container.name.Space != drawingWordNS ||
		container.name.Local != "inline" && container.name.Local != "anchor" {
		return ""
	}
	graphic := childNS(childNS(container, drawingNS, "graphic"), drawingNS, "graphicData")
	relations := singlePayload(graphic)
	if attribute(graphic, "", "uri") != diagramNS || relations == nil ||
		relations.name.Space != diagramNS || relations.name.Local != "relIds" {
		return ""
	}
	return attribute(relations, officeRelNS, "dm")
}

func (p *documentPackage) diagramParts() map[string]string {
	out := map[string]string{}
	manifest, err := parseXML(p.partData("[Content_Types].xml", nil))
	if err != nil {
		return out
	}
	types := map[string]bool{}
	for _, child := range manifest.children {
		if attribute(child, "", "ContentType") == diagramDataContentType {
			types[strings.TrimPrefix(attribute(child, "", "PartName"), "/")] = true
		}
	}
	rels, err := parseXML(p.partData(documentRelationships, nil))
	if err != nil {
		return out
	}
	for _, rel := range rels.children {
		mode := attribute(rel, "", "TargetMode")
		if rel.name.Space != packageRelNS || rel.name.Local != "Relationship" ||
			attribute(rel, "", "Type") != officeRelNS+"/diagramData" || mode != "" && mode != "Internal" {
			continue
		}
		filename := attribute(rel, "", "Target")
		if strings.HasPrefix(filename, "/") {
			filename = strings.TrimPrefix(filename, "/")
		} else {
			filename = path.Join("word", filename)
		}
		if path.Dir(filename) == "word/diagrams" && strings.HasSuffix(filename, ".xml") && types[filename] {
			out[attribute(rel, "", "Id")] = filename
		}
	}
	return out
}

func diagramPointLabel(point *node) string {
	kind := attribute(point, "", "type")
	if kind != "" && kind != "node" && kind != "asst" ||
		onOff(attribute(childNS(point, diagramNS, "prSet"), "", "phldr"), false) {
		return ""
	}
	body := childNS(point, diagramNS, "t")
	if body == nil {
		return ""
	}
	var label strings.Builder
	for _, paragraph := range body.children {
		if paragraph.name.Space != drawingNS || paragraph.name.Local != "p" {
			continue
		}
		if label.Len() != 0 {
			label.WriteByte(' ')
		}
		for _, run := range paragraph.children {
			if run.name.Space != drawingNS {
				continue
			}
			switch run.name.Local {
			case "r":
				if text := childNS(run, drawingNS, "t"); text != nil && len(text.children) == 0 {
					label.WriteString(text.text.String())
				}
			case "br":
				label.WriteByte(' ')
			}
		}
	}
	return strings.Join(strings.Fields(label.String()), " ")
}

type smartArtChild struct {
	id    string
	order uint64
}

// smartArtHierarchy projects the logical data tree. SmartArt stores separate
// presentation points and edges for the drawing, which are not content nodes.
func smartArtHierarchy(points, connections *node) *SmartArtPreview {
	if connections == nil {
		return nil
	}
	labels, ids := map[string]string{}, map[string]bool{}
	var documentID string
	for _, point := range points.children {
		if point.name.Space != diagramNS || point.name.Local != "pt" {
			continue
		}
		id, kind := attribute(point, "", "modelId"), attribute(point, "", "type")
		if id == "" || ids[id] {
			return nil
		}
		ids[id] = true
		switch kind {
		case "doc":
			if documentID != "" {
				return nil
			}
			documentID = id
		case "", "node", "asst":
			if len(labels) == maxSmartArtGraphPoints {
				return nil
			}
			labels[id] = diagramPointLabel(point)
		}
	}
	if documentID == "" || len(labels) == 0 {
		return nil
	}

	children := map[string][]smartArtChild{}
	hasParent := map[string]bool{}
	for _, connection := range connections.children {
		if connection.name.Space != diagramNS || connection.name.Local != "cxn" {
			continue
		}
		switch attribute(connection, "", "type") {
		case "presOf", "presParOf":
			continue
		case "", "parOf":
		default:
			return nil
		}
		parent, child := attribute(connection, "", "srcId"), attribute(connection, "", "destId")
		_, logicalParent := labels[parent]
		_, logicalChild := labels[child]
		order, err := strconv.ParseUint(attribute(connection, "", "srcOrd"), 10, 32)
		if (parent != documentID && !logicalParent) || !logicalChild || hasParent[child] || err != nil {
			return nil
		}
		hasParent[child] = true
		children[parent] = append(children[parent], smartArtChild{id: child, order: order})
	}
	if len(hasParent) != len(labels) {
		return nil
	}
	for _, siblings := range children {
		sort.Slice(siblings, func(i, j int) bool { return siblings[i].order < siblings[j].order })
		for i := 1; i < len(siblings); i++ {
			if siblings[i-1].order == siblings[i].order {
				return nil
			}
		}
	}

	preview := &SmartArtPreview{}
	visited := 0
	// The root has no incoming edge and each logical node has one parent.
	// Cycles can only be disconnected and are detected by the visited count.
	var walk func(string, int) bool
	walk = func(id string, parentIndex int) bool {
		for _, child := range children[id] {
			visited++
			label := labels[child.id]
			if label == "" {
				if len(children[child.id]) != 0 {
					return false
				}
				continue
			}
			childIndex := len(preview.Items)
			if childIndex < maxSmartArtItems {
				preview.appendLabel(label)
				preview.Parents = append(preview.Parents, parentIndex)
			} else {
				preview.Truncated = true
			}
			if !walk(child.id, childIndex) {
				return false
			}
		}
		return true
	}
	if !walk(documentID, -1) || visited != len(labels) || len(preview.Items) == 0 {
		return nil
	}
	return preview
}

func (p *SmartArtPreview) appendLabel(label string) {
	p.Truncated = p.Truncated || len(label) > maxSmartArtItemBytes
	p.Items = append(p.Items, reviewText(label, maxSmartArtItemBytes))
}

func previewSmartArt(data []byte) *SmartArtPreview {
	if len(data) == 0 || len(data) > maxSmartArtPartBytes {
		return nil
	}
	root, err := parseXML(data)
	if err != nil || root.name.Space != diagramNS || root.name.Local != "dataModel" {
		return nil
	}
	points := childNS(root, diagramNS, "ptLst")
	if points == nil {
		return nil
	}
	if hierarchy := smartArtHierarchy(points, childNS(root, diagramNS, "cxnLst")); hierarchy != nil {
		return hierarchy
	}
	preview := &SmartArtPreview{}
	for _, point := range points.children {
		if point.name.Space != diagramNS || point.name.Local != "pt" {
			continue
		}
		label := diagramPointLabel(point)
		if label == "" {
			continue
		}
		if len(preview.Items) == maxSmartArtItems {
			preview.Truncated = true
			break
		}
		preview.appendLabel(label)
	}
	if len(preview.Items) == 0 {
		return nil
	}
	return preview
}

func (p *documentPackage) projectSmartArt(blocks []Block, targets map[string]target) {
	var parts map[string]string
	cache := map[string]*SmartArtPreview{}
	count := 0
	project := func(paragraph *Paragraph) {
		for index := range paragraph.Runs {
			if count == maxSmartArtPreviews {
				return
			}
			run := &paragraph.Runs[index]
			if run.Object == nil || run.Object.Kind != "smartart" {
				continue
			}
			id := diagramDataID(targets[run.ID].run)
			if id == "" {
				continue
			}
			if parts == nil {
				parts = p.diagramParts()
			}
			filename := parts[id]
			if filename == "" {
				continue
			}
			preview, cached := cache[filename]
			if !cached {
				// Only the data model is read. Layout, drawing and other relationships
				// stay opaque, including links found inside the data model itself.
				preview = previewSmartArt(p.partData(filename, nil))
				cache[filename] = preview
			}
			if preview != nil {
				// A cached preview may be reused by another placement. Edit
				// capabilities are per placement and must not alter that cache.
				copy := *preview
				model := p.localBasicProcess(targets[run.ID])
				labels := model.textEdits()
				if model != nil && model.layoutID == foloomProcessLayout {
					copy.LabelLimit = maxProcessStepBytes
				}
				for item := range labels {
					copy.EditableItems = append(copy.EditableItems, item)
				}
				sort.Ints(copy.EditableItems)
				if process := model.processWithLabels(labels); process != nil {
					target := targets[run.ID]
					run.Object.DeleteEditable = p.deletableSmartArtPlacement(target, process)
					if run.Object.DeleteEditable {
						run.Object.MoveSmartArtUp, run.Object.MoveSmartArtDown = target.moveUp != nil, target.moveDown != nil
						if scalableProcessDrawing(process) {
							run.Object.SmartArtFrame = &SmartArtFrame{WidthEMU: process.frameWidth, HeightEMU: process.frameHeight}
						}
					}
					count := len(process.steps)
					appendStep, deleteLast := process.canResize(count+1), process.canResize(count-1)
					copy.ProcessEdit = &SmartArtProcessPreview{Append: appendStep, DeleteLast: deleteLast, MoveStep: true}
				}
				run.Object.SmartArt = &copy
				count++
			}
		}
	}
	for i := range blocks {
		block := &blocks[i]
		if block.Paragraph != nil {
			project(block.Paragraph)
		}
		for r := range block.Rows {
			for c := range block.Rows[r].Cells {
				for p := range block.Rows[r].Cells[c].Paragraphs {
					project(&block.Rows[r].Cells[c].Paragraphs[p])
				}
			}
		}
	}
}
