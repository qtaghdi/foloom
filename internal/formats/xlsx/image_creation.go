package xlsx

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"image"
	"strings"

	"github.com/xuri/excelize/v2"
)

const maxInsertedImageBytes = 512 << 10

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
	return addWorkbookDrawing(content, op.Sheet, "image", "xl/media", kind, "image/"+kind, raw, func(id uint32, rid string) []byte {
		return pictureAnchor(column-1, row-1, config, id, rid)
	})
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
			if depth == 1 && element.Name != (xml.Name{Space: spreadsheetNamespace, Local: "worksheet"}) {
				return nil, fmt.Errorf("unsupported worksheet root")
			}
			if depth != 2 {
				continue
			}
			if element.Name.Space != spreadsheetNamespace || element.Name.Local == "drawing" {
				return nil, fmt.Errorf("drawing insertion is unavailable on a sheet with an unsupported extension or drawing reference")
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
				item := fmt.Appendf(nil, `<drawing xmlns="%s" xmlns:r="%s" r:id="%s"/>`, spreadsheetNamespace, officeRelNS, id)
				return replaceValidationBytes(source, insert, insert, item), nil
			}
			depth--
		}
	}
}

func pictureAnchor(column, row int, image image.Config, id uint32, rid string) []byte {
	w, h := image.Width, image.Height
	if w > 480 {
		w, h = 480, max(1, h*480/w)
	}
	if h > 320 {
		w, h = max(1, w*320/h), 320
	}
	return fmt.Appendf(nil, `<xdr:oneCellAnchor xmlns:xdr="%s" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="%s"><xdr:from><xdr:col>%d</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>%d</xdr:row><xdr:rowOff>0</xdr:rowOff></xdr:from>
 <xdr:ext cx="%d" cy="%d"/><xdr:pic><xdr:nvPicPr><xdr:cNvPr id="%d" name="Picture %d"/><xdr:cNvPicPr><a:picLocks noChangeAspect="1"/></xdr:cNvPicPr></xdr:nvPicPr>
 <xdr:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></xdr:blipFill>
 <xdr:spPr><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></xdr:spPr></xdr:pic><xdr:clientData/></xdr:oneCellAnchor>`,
		drawingNamespace, officeRelNS, column, row, w*emuPerPixel, h*emuPerPixel, id, id, rid)
}
