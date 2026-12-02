package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
)

const drawingNamespace = "http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing"
const chartNamespace = "http://schemas.openxmlformats.org/drawingml/2006/chart"

func localPartReference(parts map[string]*zip.File, owner, id, kind string) (string, error) {
	relsPath := partRelationshipsPath(owner)
	rels, err := readPackageXML[packageRelationships](parts, relsPath)
	if err != nil {
		return "", err
	}
	target := ""
	for _, rel := range rels.Items {
		if rel.ID != id {
			continue
		}
		if target != "" || rel.Type != officeRelNS+"/"+kind || rel.Mode == "External" || strings.ContainsAny(rel.Target, ":?#\\") {
			return "", fmt.Errorf("unsupported or ambiguous %s relationship", kind)
		}
		target = resolvePackageTarget(owner, rel.Target)
	}
	if target == "" || parts[target] == nil {
		return "", fmt.Errorf("missing local %s relationship", kind)
	}
	return target, nil
}

func partRelationshipsPath(part string) string {
	return path.Join(path.Dir(part), "_rels", path.Base(part)+".rels")
}

func independentDrawingReference(parts map[string]*zip.File, part, parentDir, kind string) error {
	owners := 0
	for name := range parts {
		if path.Dir(name) != path.Join(parentDir, "_rels") || !strings.HasSuffix(name, ".xml.rels") {
			continue
		}
		owner := path.Join(parentDir, strings.TrimSuffix(path.Base(name), ".rels"))
		if parts[owner] == nil {
			continue
		}
		rels, err := readPackageXML[packageRelationships](parts, name)
		if err != nil {
			return err
		}
		for _, rel := range rels.Items {
			if rel.Type == officeRelNS+"/"+kind && rel.Mode != "External" && resolvePackageTarget(owner, rel.Target) == part {
				owners++
			}
		}
	}
	if owners != 1 {
		return fmt.Errorf("shared or ambiguous %s parts cannot be edited", kind)
	}
	return nil
}

func drawingShapeID(raw []byte) (uint32, error) {
	d := xml.NewDecoder(bytes.NewReader(raw))
	var maxID uint64
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, err
		}
		elem, ok := token.(xml.StartElement)
		if !ok || elem.Name != (xml.Name{Space: drawingNamespace, Local: "cNvPr"}) {
			continue
		}
		for _, attr := range elem.Attr {
			if attr.Name == (xml.Name{Local: "id"}) {
				id, err := strconv.ParseUint(attr.Value, 10, 32)
				if err != nil || id >= 1<<32-1 {
					return 0, fmt.Errorf("existing drawing shape identifier exceeds supported bounds")
				}
				maxID = max(maxID, id)
			}
		}
	}
	return uint32(maxID + 1), nil
}

func drawingRelationshipID(raw []byte) (string, error) {
	var rels packageRelationships
	if err := xml.Unmarshal(raw, &rels); err != nil {
		return "", err
	}
	used := make(map[string]bool, len(rels.Items))
	for _, rel := range rels.Items {
		if rel.ID == "" || used[rel.ID] {
			return "", fmt.Errorf("existing drawing relationship identifiers are ambiguous")
		}
		used[rel.ID] = true
	}
	for id := 1; id <= len(used)+1; id++ {
		candidate := fmt.Sprintf("rIdFoloom%d", id)
		if !used[candidate] {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("cannot allocate drawing relationship")
}

func addWorkbookDrawing(content []byte, sheet, kind, assetDir, extension, mime string, asset []byte, anchor func(uint32, string) []byte) ([]byte, error) {
	parts, sheetPart, _, err := conditionalPackageParts(content, sheet)
	if err != nil {
		return nil, err
	}
	if path.Dir(sheetPart) != "xl/worksheets" {
		return nil, fmt.Errorf("drawing insertion needs a standard worksheet part")
	}
	sheetXML, err := readWorksheetForValidation(parts[sheetPart])
	if err != nil {
		return nil, err
	}
	var worksheet worksheetPackage
	if err := xml.Unmarshal(sheetXML, &worksheet); err != nil {
		return nil, err
	}
	typePath := "[Content_Types].xml"
	types, err := readWorksheetForValidation(parts[typePath])
	if err != nil {
		return nil, err
	}
	var assetPart, drawingPart string
	for id := 1; id <= len(parts)+1; id++ {
		assetPart = fmt.Sprintf("%s/foloom%s%d.%s", assetDir, kind, id, extension)
		drawingPart = fmt.Sprintf("xl/drawings/foloomDrawing%d.xml", id)
		if parts[assetPart] == nil && parts[drawingPart] == nil && parts[partRelationshipsPath(drawingPart)] == nil &&
			!bytes.Contains(types, []byte(assetPart)) && !bytes.Contains(types, []byte(drawingPart)) {
			break
		}
		if id == len(parts)+1 {
			return nil, fmt.Errorf("cannot allocate drawing package parts")
		}
	}
	typeEntries := fmt.Appendf(nil, `<Override xmlns="%s" PartName="/%s" ContentType="%s"/>`, contentTypesNS, assetPart, mime)
	replacements := map[string][]byte{}
	additions := map[string][]byte{assetPart: asset}
	relationTarget := "../" + path.Base(assetDir) + "/" + path.Base(assetPart)
	if worksheet.Drawing.RID != "" {
		drawingPart, err = localPartReference(parts, sheetPart, worksheet.Drawing.RID, "drawing")
		if err != nil {
			return nil, err
		}
		if path.Dir(drawingPart) != "xl/drawings" {
			return nil, fmt.Errorf("unsupported worksheet drawing path")
		}
		if err := independentDrawingReference(parts, drawingPart, "xl/worksheets", "drawing"); err != nil {
			return nil, err
		}
		drawingXML, err := readWorksheetForValidation(parts[drawingPart])
		if err != nil {
			return nil, err
		}
		shapeID, err := drawingShapeID(drawingXML)
		if err != nil {
			return nil, err
		}
		relsPart := partRelationshipsPath(drawingPart)
		relsXML, err := readWorksheetForValidation(parts[relsPart])
		if err != nil {
			return nil, err
		}
		id, err := drawingRelationshipID(relsXML)
		if err != nil {
			return nil, err
		}
		replacements[drawingPart], err = appendPackageElement(drawingXML, drawingNamespace, "wsDr", anchor(shapeID, id))
		if err != nil {
			return nil, err
		}
		replacements[relsPart], err = appendPackageElement(relsXML, packageRelNS, "Relationships", drawingRelationshipElement(id, kind, relationTarget))
		if err != nil {
			return nil, err
		}
	} else {
		typeEntries = fmt.Appendf(typeEntries, `<Override xmlns="%s" PartName="/%s" ContentType="application/vnd.openxmlformats-officedocument.drawing+xml"/>`, contentTypesNS, drawingPart)
		sheetRels := partRelationshipsPath(sheetPart)
		id := "rIdFoloom1"
		var relsXML []byte
		if parts[sheetRels] != nil {
			relsXML, err = readWorksheetForValidation(parts[sheetRels])
			if err != nil {
				return nil, err
			}
			id, err = drawingRelationshipID(relsXML)
			if err != nil {
				return nil, err
			}
		}
		replacements[sheetPart], err = insertDrawingInWorksheet(sheetXML, id)
		if err != nil {
			return nil, err
		}
		sheetRelation := drawingRelationshipElement(id, "drawing", "../drawings/"+path.Base(drawingPart))
		if relsXML == nil {
			additions[sheetRels] = fmt.Appendf(nil, `<Relationships xmlns="%s">%s</Relationships>`, packageRelNS, sheetRelation)
		} else {
			replacements[sheetRels], err = appendPackageElement(relsXML, packageRelNS, "Relationships", sheetRelation)
			if err != nil {
				return nil, err
			}
		}
		additions[drawingPart] = fmt.Appendf(nil, `<xdr:wsDr xmlns:xdr="%s">%s</xdr:wsDr>`, drawingNamespace, anchor(1, "rId1"))
		additions[partRelationshipsPath(drawingPart)] = fmt.Appendf(nil, `<Relationships xmlns="%s">%s</Relationships>`, packageRelNS, drawingRelationshipElement("rId1", kind, relationTarget))
	}
	replacements[typePath], err = appendPackageElement(types, contentTypesNS, "Types", typeEntries)
	if err != nil {
		return nil, err
	}
	return patchZIPParts(content, replacements, additions)
}

func drawingRelationshipElement(id, kind, target string) []byte {
	return fmt.Appendf(nil, `<Relationship xmlns="%s" Id="%s" Type="%s/%s" Target="%s"/>`, packageRelNS, id, officeRelNS, kind, target)
}
