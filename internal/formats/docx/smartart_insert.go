package docx

import (
	"fmt"
	"strings"
)

const (
	foloomProcessLayout = "urn:foloom:smartart:basic-process:1"
	foloomProcessColors = "urn:foloom:smartart:process-colors:1"
	foloomProcessStyle  = "urn:foloom:smartart:process-style:1"
	processInsertWidth  = 4750000
	processInsertHeight = 1300000
	processBoxColor     = "167D79"
	processArrowColor   = "849E9B"
	processLabelColor   = "FFFFFF"
)

type SmartArtInsert struct {
	Labels []string `json:"labels" jsonschema:"2 to 12 ordered labels, each plain text of up to 48 UTF-8 bytes"`
}

func (p *documentPackage) insertSmartArt(paragraph *node, labels []string, drawingID uint32, parts map[string][]byte) (replacement, error) {
	if len(labels) < minProcessSteps || len(labels) > maxProcessSteps {
		return replacement{}, fmt.Errorf("DOCX Basic Process requires 2 to 12 labels")
	}
	for _, label := range labels {
		if !validProcessAppendLabel(label) {
			return replacement{}, fmt.Errorf("DOCX Basic Process requires plain labels of up to 48 bytes")
		}
	}
	// Brand-new Foloom documents have no settings. Word needs modern
	// compatibility mode for native SmartArt recognition in those documents.
	_, _, settings, err := p.pageSettings(parts)
	if modernControlMode(settings, err) != "15" {
		return replacement{}, fmt.Errorf("DOCX Basic Process requires Word compatibility mode 15")
	}
	if settings == nil {
		filename, err := p.addWordPart(parts, "settings", "rIdFoloomDiagramSettings")
		if err != nil {
			return replacement{}, err
		}
		parts[filename] = []byte(repeatCompatibilitySetting)
	}

	drawingFile := p.availablePart(parts, "word/diagrams/foloom-drawing", ".xml")
	drawingRel, err := p.addRelatedPart(parts, drawingFile, smartArtDrawingRel, smartArtDrawingType, fmt.Sprintf("rIdFoloomDiagram%d_drawing", drawingID))
	if err != nil {
		return replacement{}, err
	}
	data, drawing, err := nativeProcessXML(labels, drawingRel)
	if err != nil {
		return replacement{}, err
	}
	parts[drawingFile] = []byte(drawing)
	artParts := []struct{ name, relType, contentType, content string }{
		{"layout", officeRelNS + "/diagramLayout", smartArtLayoutType, nativeProcessLayoutXML()},
		{"style", officeRelNS + "/diagramQuickStyle", "application/vnd.openxmlformats-officedocument.drawingml.diagramStyle+xml", nativeProcessStyleXML()},
		{"colors", officeRelNS + "/diagramColors", "application/vnd.openxmlformats-officedocument.drawingml.diagramColors+xml", nativeProcessColorsXML()},
		{"data", officeRelNS + "/diagramData", diagramDataContentType, data},
	}
	var ids [4]string
	for i, part := range artParts {
		filename := p.availablePart(parts, "word/diagrams/foloom-"+part.name, ".xml")
		id, err := p.addRelatedPart(parts, filename, part.relType, part.contentType, fmt.Sprintf("rIdFoloomDiagram%d_%s", drawingID, part.name))
		if err != nil {
			return replacement{}, err
		}
		ids[i] = id
		parts[filename] = []byte(part.content)
	}
	wordDrawing := fmt.Sprintf(`<dwc:r xmlns:dwc="%s" xmlns:wp="%s" xmlns:a="%s" xmlns:dgm="%s" xmlns:r="%s"><dwc:drawing><wp:inline distT="0" distR="0" distB="0" distL="0"><wp:extent cx="%d" cy="%d"/><wp:docPr id="%d" name="Diagram %d" descr="Foloom Basic Process"/><wp:cNvGraphicFramePr/><a:graphic><a:graphicData uri="%s"><dgm:relIds r:dm="%s" r:lo="%s" r:qs="%s" r:cs="%s"/></a:graphicData></a:graphic></wp:inline></dwc:drawing></dwc:r>`,
		wordNS, drawingWordNS, drawingNS, diagramNS, officeRelNS, processInsertWidth, processInsertHeight, drawingID, drawingID, diagramNS, ids[3], ids[0], ids[1], ids[2])
	return appendParagraphContent(p.document, paragraph, wordDrawing), nil
}

func nativeProcessXML(labels []string, drawingRel string) (string, string, error) {
	var points, edges, shapes strings.Builder
	identities := make([]string, 13*len(labels)-3)
	for i := range identities {
		id, err := newProcessID()
		if err != nil {
			return "", "", err
		}
		identities[i] = id
	}
	edgeIndex := 6 * len(labels)
	point := func(id, attrs, contents string) {
		fmt.Fprintf(&points, `<dgm:pt modelId="%s"%s>%s</dgm:pt>`, id, attrs, contents)
	}
	presented := func(id, owner, role, style string, position, count int) {
		point(id, ` type="pres"`, fmt.Sprintf(`<dgm:prSet presAssocID="%s" presName="%s" presStyleLbl="%s" presStyleIdx="%d" presStyleCnt="%d"/><dgm:spPr/>`, owner, role, style, position, count))
	}
	edge := func(kind, src, dst string, order int, extra string) string {
		id := identities[edgeIndex]
		edgeIndex++
		if kind != "parOf" {
			extra = ` presId="` + foloomProcessLayout + `"`
		}
		fmt.Fprintf(&edges, `<dgm:cxn modelId="%s" type="%s" srcId="%s" destId="%s" srcOrd="%d" destOrd="0"%s/>`, id, kind, src, dst, order, extra)
		return id
	}
	doc, root := identities[0], identities[1]
	point(doc, ` type="doc"`, `<dgm:prSet loTypeId="`+foloomProcessLayout+`" loCatId="process" qsTypeId="`+foloomProcessStyle+`" qsCatId="simple" csTypeId="`+foloomProcessColors+`" csCatId="accent1" phldr="1"/><dgm:spPr/>`)
	presented(root, doc, "Name0", "", 0, 0)
	edge("presOf", doc, root, 0, "")
	const margin = 40000
	const arrowPerBox = 35
	stepWidth := (processInsertWidth - 2*margin) * 100 / (len(labels)*100 + (len(labels)-1)*arrowPerBox)
	advance := stepWidth + stepWidth*arrowPerBox/100
	for i, label := range labels {
		base := 2 + 6*i
		logical, parent, sibling, display := identities[base], identities[base+1], identities[base+2], identities[base+3]
		next := i+1 < len(labels)
		cxn := edge("parOf", doc, logical, i, fmt.Sprintf(` parTransId="%s" sibTransId="%s"`, parent, sibling))
		point(logical, "", `<dgm:spPr/><dgm:t>`+processInsertText(label, false, 1100)+`</dgm:t>`)
		point(parent, ` type="parTrans" cxnId="`+cxn+`"`, "<dgm:spPr/>")
		siblingText := ""
		if next {
			siblingText = `<dgm:t><a:bodyPr/><a:lstStyle/><a:p/></dgm:t>`
		}
		point(sibling, ` type="sibTrans" cxnId="`+cxn+`"`, "<dgm:spPr/>"+siblingText)
		presented(display, logical, "node", "node1", i, len(labels))
		edge("presOf", logical, display, 0, "")
		edge("presParOf", root, display, 2*i, "")
		x := margin + i*advance
		fmt.Fprint(&shapes, processInsertShape(display, "roundRect", label, x, 65000, stepWidth, 1170000))
		if !next {
			continue
		}
		arrow, caption := identities[base+4], identities[base+5]
		presented(arrow, sibling, "sibTrans", "sibTrans2D1", i, len(labels)-1)
		presented(caption, sibling, "connectorText", "sibTrans2D1", i, len(labels)-1)
		edge("presOf", sibling, arrow, 0, "")
		edge("presOf", sibling, caption, 1, "")
		edge("presParOf", root, arrow, 2*i+1, "")
		edge("presParOf", arrow, caption, 0, "")
		fmt.Fprint(&shapes, processInsertShape(arrow, "rightArrow", "", x+stepWidth+stepWidth/20, 580000, stepWidth/4, 140000))
	}
	data := `<dgm:dataModel xmlns:dgm="` + diagramNS + `" xmlns:a="` + drawingNS + `"><dgm:ptLst>` + points.String() +
		`</dgm:ptLst><dgm:cxnLst>` + edges.String() + `</dgm:cxnLst><dgm:bg/><dgm:whole/><dgm:extLst><a:ext uri="` + smartArtDrawingNS +
		`"><dsp:dataModelExt xmlns:dsp="` + smartArtDrawingNS + `" relId="` + drawingRel + `" minVer="` + diagramNS + `"/></a:ext></dgm:extLst></dgm:dataModel>`
	drawing := `<dsp:drawing xmlns:dsp="` + smartArtDrawingNS + `" xmlns:a="` + drawingNS +
		`"><dsp:spTree><dsp:nvGrpSpPr><dsp:cNvPr id="0" name=""/><dsp:cNvGrpSpPr/></dsp:nvGrpSpPr><dsp:grpSpPr/>` +
		shapes.String() + `</dsp:spTree></dsp:drawing>`
	return data, drawing, nil
}

func processInsertText(label string, cached bool, size int) string {
	format, paragraph := "<a:bodyPr/>", ""
	if cached {
		format = `<a:bodyPr anchor="ctr" lIns="10000" rIns="10000" tIns="10000" bIns="10000" wrap="square" vert="horz" anchorCtr="0" numCol="1"><a:noAutofit/></a:bodyPr>`
		paragraph = `<a:pPr algn="ctr"><a:buNone/></a:pPr>`
	}
	font := fmt.Sprintf(`<a:rPr lang="en-US" sz="%d"/>`, size)
	end := ""
	if cached {
		const color = `<a:solidFill><a:srgbClr val="` + processLabelColor + `"/></a:solidFill>`
		font = fmt.Sprintf(`<a:rPr lang="en-US" sz="%d" kern="1200">%s</a:rPr>`, size, color)
		end = fmt.Sprintf(`<a:endParaRPr lang="en-US" sz="%d" kern="1200">%s</a:endParaRPr>`, size, color)
	}
	return format + `<a:lstStyle/><a:p>` + paragraph + `<a:r>` + font + `<a:t>` + escapeText(label) + `</a:t></a:r>` + end + `</a:p>`
}

// Cached labels shrink with the box width. The frame reserves enough height
// for the wrapped text when an authored process grows to twelve steps.
func processAuthorFont(width int) int {
	return max(550, min(1100, width/900))
}

func processInsertShape(id, geometry, label string, x, y, w, h int) string {
	box := fmt.Sprintf(`<a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/>`, x, y, w, h)
	adjustment, color, text := `<a:gd name="adj" fmla="val 10000"/>`, processBoxColor, ""
	if geometry == "rightArrow" {
		adjustment = `<a:gd name="adj1" fmla="val 60000"/><a:gd name="adj2" fmla="val 50000"/>`
		color = processArrowColor
	} else {
		text = `<dsp:txBody>` + processInsertText(label, true, processAuthorFont(w)) + `</dsp:txBody>`
	}
	return `<dsp:sp modelId="` + id + `"><dsp:nvSpPr><dsp:cNvPr id="0" name=""/><dsp:cNvSpPr/></dsp:nvSpPr><dsp:spPr><a:xfrm>` +
		box + `</a:xfrm><a:prstGeom prst="` + geometry + `"><a:avLst>` + adjustment + `</a:avLst></a:prstGeom><a:solidFill><a:srgbClr val="` +
		color + `"/></a:solidFill><a:ln><a:noFill/></a:ln></dsp:spPr><dsp:style>` + processInsertStyleRef +
		`</dsp:style>` + text + `<dsp:txXfrm>` + box + `</dsp:txXfrm></dsp:sp>`
}

const processInsertStyleRef = `<a:lnRef idx="0"><a:scrgbClr r="0" g="0" b="0"/></a:lnRef><a:fillRef idx="1"><a:scrgbClr r="0" g="0" b="0"/></a:fillRef><a:effectRef idx="0"><a:scrgbClr r="0" g="0" b="0"/></a:effectRef><a:fontRef idx="minor"><a:srgbClr val="` + processLabelColor + `"/></a:fontRef>`

func nativeProcessLayoutXML() string {
	return `<dgm:layoutDef xmlns:dgm="` + diagramNS + `" uniqueId="` + foloomProcessLayout + `"><dgm:title val="Foloom Basic Process"/><dgm:catLst><dgm:cat type="process" pri="100"/></dgm:catLst>
<dgm:layoutNode name="Name0"><dgm:alg type="lin"><dgm:param type="linDir" val="fromL"/></dgm:alg><dgm:shape/><dgm:presOf/>
<dgm:constrLst>
<dgm:constr type="w" for="ch" ptType="node" refType="w"/>
<dgm:constr type="h" for="ch" ptType="node" refType="h" fact="0.9"/>
<dgm:constr type="w" for="ch" ptType="sibTrans" refType="w" refFor="ch" refPtType="node" op="equ" fact="0.35"/>
<dgm:constr type="h" for="ch" ptType="sibTrans" refType="h" fact="0.14"/>
<dgm:constr type="primFontSz" for="ch" ptType="node" op="equ" val="11"/>
</dgm:constrLst>
<dgm:forEach name="steps" axis="ch" ptType="node">
<dgm:layoutNode name="node" styleLbl="node1"><dgm:alg type="tx"/><dgm:shape type="roundRect"/><dgm:presOf axis="self" ptType="node"/><dgm:ruleLst><dgm:rule type="primFontSz" val="5"/></dgm:ruleLst></dgm:layoutNode>
<dgm:forEach name="transitions" axis="followSib" ptType="sibTrans" cnt="1">
<dgm:layoutNode name="sibTrans" styleLbl="sibTrans2D1"><dgm:alg type="sp"/><dgm:shape type="rightArrow"/><dgm:presOf axis="self"/>
<dgm:layoutNode name="connectorText" styleLbl="sibTrans2D1"><dgm:alg type="tx"/><dgm:shape type="rect" hideGeom="1"/><dgm:presOf axis="self"/></dgm:layoutNode>
</dgm:layoutNode></dgm:forEach></dgm:forEach></dgm:layoutNode></dgm:layoutDef>`
}

func nativeProcessStyleXML() string {
	const item = `<dgm:scene3d><a:camera prst="orthographicFront"/><a:lightRig rig="threePt" dir="t"/></dgm:scene3d><dgm:sp3d/><dgm:txPr/><dgm:style>` + processInsertStyleRef + `</dgm:style>`
	return `<dgm:styleDef xmlns:dgm="` + diagramNS + `" xmlns:a="` + drawingNS + `" uniqueId="` + foloomProcessStyle + `"><dgm:title val="Foloom Process"/><dgm:catLst><dgm:cat type="simple" pri="100"/></dgm:catLst><dgm:styleLbl name="node1">` + item +
		`</dgm:styleLbl><dgm:styleLbl name="sibTrans2D1">` + item + `</dgm:styleLbl></dgm:styleDef>`
}

func nativeProcessColorsXML() string {
	palette := func(role, fill string) string {
		return `<dgm:styleLbl name="` + role + `"><dgm:fillClrLst meth="repeat"><a:srgbClr val="` + fill +
			`"/></dgm:fillClrLst><dgm:txFillClrLst meth="repeat"><a:srgbClr val="` + processLabelColor + `"/></dgm:txFillClrLst></dgm:styleLbl>`
	}
	return `<dgm:colorsDef xmlns:dgm="` + diagramNS + `" xmlns:a="` + drawingNS + `" uniqueId="` + foloomProcessColors +
		`"><dgm:title val="Foloom Process"/><dgm:catLst><dgm:cat type="accent1" pri="100"/></dgm:catLst>` +
		palette("node1", processBoxColor) + palette("sibTrans2D1", processArrowColor) + `</dgm:colorsDef>`
}
