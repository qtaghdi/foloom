package xlsx

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"image"
	"path"
	"strings"

	"github.com/xuri/excelize/v2"
)

const (
	maxInsertedImageBytes = 512 << 10
	xlsxMainNS            = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
)

func decodePictureForInsert(encoded string) ([]byte, string, image.Config, error) {
	if len(encoded) == 0 || len(encoded) > base64.StdEncoding.EncodedLen(maxInsertedImageBytes) || strings.ContainsAny(encoded, "\r\n") {
		return nil, "", image.Config{}, fmt.Errorf("select a PNG or JPEG up to 512 KiB")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) > maxInsertedImageBytes {
		return nil, "", image.Config{}, fmt.Errorf("select a PNG or JPEG up to 512 KiB")
	}
	config, kind, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (kind != "png" && kind != "jpeg") || config.Width < 1 || config.Height < 1 ||
		config.Width > 2048 || config.Height > 2048 {
		return nil, "", image.Config{}, fmt.Errorf("select a supported PNG or JPEG up to 2048 × 2048 pixels")
	}
	if _, _, err := image.Decode(bytes.NewReader(raw)); err != nil {
		return nil, "", image.Config{}, fmt.Errorf("the picture data is incomplete")
	}
	return raw, kind, config, nil
}

func addPictureToWorkbook(content []byte, op Operation) ([]byte, error) {
	column, row, err := excelize.CellNameToCoordinates(strings.ToUpper(op.Cell))
	if err != nil {
		return nil, err
	}
	raw, kind, config, err := decodePictureForInsert(op.ImageBase64)
	if err != nil {
		return nil, err
	}
	parts, sheet, _, err := conditionalPackageParts(content, op.Sheet)
	if err != nil {
		return nil, err
	}
	if path.Dir(sheet) != "xl/worksheets" {
		return nil, fmt.Errorf("picture insertion needs a standard worksheet part")
	}
	worksheet, err := readWorksheetForValidation(parts[sheet])
	if err != nil {
		return nil, err
	}
	sheetRels := path.Join(path.Dir(sheet), "_rels", path.Base(sheet)+".rels")
	used := map[string]bool{}
	var relsSource []byte
	if parts[sheetRels] != nil {
		relsSource, err = readWorksheetForValidation(parts[sheetRels])
		if err != nil {
			return nil, err
		}
		var rels packageRelationships
		if err := xml.Unmarshal(relsSource, &rels); err != nil {
			return nil, err
		}
		for _, rel := range rels.Items {
			if rel.Type == officeRelNS+"/drawing" {
				return nil, fmt.Errorf("picture insertion is available on a sheet without an existing drawing")
			}
			used[rel.ID] = true
		}
	}
	rid := "rIdFoloomDrawing"
	if used[rid] {
		return nil, fmt.Errorf("cannot allocate an independent drawing relationship")
	}
	updatedSheet, err := insertDrawingInWorksheet(worksheet, rid)
	if err != nil {
		return nil, err
	}
	types, err := readWorksheetForValidation(parts["[Content_Types].xml"])
	if err != nil {
		return nil, err
	}
	var drawing, drawingRels, media string
	for id := 1; ; id++ {
		drawing = fmt.Sprintf("xl/drawings/foloomPicture%d.xml", id)
		drawingRels = fmt.Sprintf("xl/drawings/_rels/foloomPicture%d.xml.rels", id)
		media = fmt.Sprintf("xl/media/foloomPicture%d.%s", id, kind)
		if parts[drawing] == nil && parts[drawingRels] == nil && parts[media] == nil &&
			!bytes.Contains(types, []byte(drawing)) && !bytes.Contains(types, []byte(media)) {
			break
		}
	}

	typeEntries := fmt.Appendf(nil, `<Override xmlns="%s" PartName="/%s" ContentType="application/vnd.openxmlformats-officedocument.drawing+xml"/><Override xmlns="%s" PartName="/%s" ContentType="image/%s"/>`,
		contentTypesNS, drawing, contentTypesNS, media, kind)
	updatedTypes, err := appendPackageElement(types, contentTypesNS, "Types", typeEntries)
	if err != nil {
		return nil, err
	}
	replacements := map[string][]byte{sheet: updatedSheet, "[Content_Types].xml": updatedTypes}
	additions := map[string][]byte{
		drawing:     makePictureDrawing(column-1, row-1, config),
		drawingRels: pictureRelationship("rId1", "image", "../media/"+path.Base(media)),
		media:       raw,
	}
	sheetRelation := fmt.Appendf(nil, `<Relationship xmlns="%s" Id="%s" Type="%s/drawing" Target="../drawings/%s"/>`, packageRelNS, rid, officeRelNS, path.Base(drawing))
	if relsSource == nil {
		additions[sheetRels] = fmt.Appendf(nil, `<Relationships xmlns="%s">%s</Relationships>`, packageRelNS, sheetRelation)
	} else if replacements[sheetRels], err = appendPackageElement(relsSource, packageRelNS, "Relationships", sheetRelation); err != nil {
		return nil, err
	}
	return patchZIPParts(content, replacements, additions)
}

func pictureRelationship(id, kind, target string) []byte {
	return fmt.Appendf(nil, `<Relationships xmlns="%s"><Relationship Id="%s" Type="%s/%s" Target="%s"/></Relationships>`, packageRelNS, id, officeRelNS, kind, target)
}

func insertDrawingInWorksheet(source []byte, id string) ([]byte, error) {
	reader := xml.NewDecoder(bytes.NewReader(source))
	var depth, after int
	insert := -1
	for {
		start := int(reader.InputOffset())
		token, err := reader.Token()
		if err != nil {
			return nil, err
		}
		switch element := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 && element.Name != (xml.Name{Space: xlsxMainNS, Local: "worksheet"}) {
				return nil, fmt.Errorf("unsupported worksheet root")
			}
			if depth != 2 {
				continue
			}
			if element.Name.Space != xlsxMainNS || element.Name.Local == "drawing" {
				return nil, fmt.Errorf("picture insertion is unavailable on a sheet with an existing drawing or extension")
			}
			switch element.Name.Local {
			case "sheetData":
				after = start
			case "legacyDrawing", "legacyDrawingHF", "picture", "oleObjects", "controls", "webPublishItems", "tableParts", "extLst":
				if insert < 0 {
					insert = start
				}
			}
		case xml.EndElement:
			if depth == 1 {
				if insert < 0 {
					insert = start
				}
				if after == 0 || after >= insert {
					return nil, fmt.Errorf("worksheet has no supported insertion position")
				}
				item := fmt.Appendf(nil, `<drawing xmlns="%s" xmlns:r="%s" r:id="%s"/>`, xlsxMainNS, officeRelNS, id)
				return replaceValidationBytes(source, insert, insert, item), nil
			}
			depth--
		}
	}
}

func makePictureDrawing(column, row int, image image.Config) []byte {
	w, h := image.Width, image.Height
	if w > 480 {
		w, h = 480, max(1, h*480/w)
	}
	if h > 320 {
		w, h = max(1, w*320/h), 320
	}
	return fmt.Appendf(nil, `<xdr:wsDr xmlns:xdr="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing"
 xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="%s">
 <xdr:oneCellAnchor><xdr:from><xdr:col>%d</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>%d</xdr:row><xdr:rowOff>0</xdr:rowOff></xdr:from>
 <xdr:ext cx="%d" cy="%d"/><xdr:pic><xdr:nvPicPr><xdr:cNvPr id="1" name="Picture 1"/><xdr:cNvPicPr><a:picLocks noChangeAspect="1"/></xdr:cNvPicPr></xdr:nvPicPr>
 <xdr:blipFill><a:blip r:embed="rId1"/><a:stretch><a:fillRect/></a:stretch></xdr:blipFill>
 <xdr:spPr><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></xdr:spPr></xdr:pic><xdr:clientData/></xdr:oneCellAnchor></xdr:wsDr>`,
		officeRelNS, column, row, w*emuPerPixel, h*emuPerPixel)
}
