package pptx

import (
	"encoding/xml"
	"strconv"
	"strings"
)

type pictureShapeScan struct {
	invalid         bool
	stretch, preset bool
	embed           string
	crop, fillRect  bool
	appearance      ObjectPreview
}

func (scan *pictureShapeScan) visit(path []xml.Name, node xml.StartElement) {
	if scan.invalid {
		return
	}
	switch previewElementPath(path) {
	case "nvPicPr", "nvPicPr/cNvPicPr", "nvPicPr/nvPr", "nvPicPr/cNvPicPr/picLocks",
		"spPr/prstGeom/avLst", "spPr/noFill", "spPr/ln/noFill", "spPr/xfrm/off", "spPr/xfrm/ext":
		return
	case "nvPicPr/cNvPr":
		scan.invalid = activeLock(node, "hidden")
	case "spPr":
		scan.invalid = !knownPreviewAttributes(node, func(name, value string) bool { return name == "bwMode" && value == "auto" })
	case "blipFill":
		scan.invalid = !knownPreviewAttributes(node, func(name, value string) bool {
			dpi, err := strconv.ParseUint(value, 10, 32)
			return name == "dpi" && err == nil && dpi <= 1200 || name == "rotWithShape" && (value == "1" || value == "true")
		})
	case "blipFill/blip":
		if scan.embed != "" {
			scan.invalid = true
			return
		}
		for _, attr := range node.Attr {
			switch {
			case attr.Name == (xml.Name{Space: officeRelNS, Local: "embed"}) && attr.Value != "":
				scan.embed = attr.Value
			case attr.Name == (xml.Name{Local: "cstate"}):
				// Compression state does not change the decoded picture.
			case attr.Name.Space == "xmlns" || attr.Name.Local == "xmlns":
			default:
				scan.invalid = true
			}
		}
	case "blipFill/srcRect":
		scan.invalid = scan.crop || !knownPreviewAttributes(node, scan.cropAttribute)
		scan.crop = true
	case "blipFill/stretch":
		scan.invalid = scan.stretch || !knownPreviewAttributes(node, func(_, _ string) bool { return false })
		scan.stretch = true
	case "blipFill/stretch/fillRect":
		scan.invalid = scan.fillRect || !knownPreviewAttributes(node, func(name, value string) bool {
			return strings.Contains("ltrb", name) && len(name) == 1 && value == "0"
		})
		scan.fillRect = true
	case "spPr/xfrm":
		scan.invalid = !knownPreviewAttributes(node, scan.appearance.transformAttribute)
	case "spPr/prstGeom":
		scan.invalid = scan.preset || unqualifiedAttr(node, "prst") != "rect"
		scan.preset = true
	case "spPr/ln":
		// Impress exports an explicit invisible line for ordinary pictures.
		scan.invalid = !knownPreviewAttributes(node, func(name, value string) bool { return name == "w" && value == "0" })
	default:
		scan.invalid = true
	}
}

func (scan *pictureShapeScan) cropAttribute(name, value string) bool {
	if len(name) != 1 {
		return false
	}
	index := strings.Index("ltrb", name)
	amount, err := strconv.Atoi(value)
	if index < 0 || err != nil || amount < 0 || amount > 95000 {
		return false
	}
	scan.appearance.Crop[index] = amount
	return true
}

func (member canvasMember) pictureAppearance() *ObjectPreview {
	scan := member.picturePreview
	if scan == nil || scan.invalid || scan.embed == "" || member.embedID == "" || !scan.stretch || !scan.preset ||
		scan.appearance.Crop[0]+scan.appearance.Crop[2] > 95000 ||
		scan.appearance.Crop[1]+scan.appearance.Crop[3] > 95000 {
		return nil
	}
	appearance := scan.appearance
	appearance.Kind = "picture"
	return &appearance
}

func (appearance *ObjectPreview) transformAttribute(name, value string) bool {
	if name == "rot" {
		rotation, err := strconv.Atoi(value)
		if err != nil || rotation <= -21600000 || rotation >= 21600000 {
			return false
		}
		appearance.Rotation = rotation
		return true
	}
	return (name == "flipH" || name == "flipV") && (value == "0" || value == "false")
}
