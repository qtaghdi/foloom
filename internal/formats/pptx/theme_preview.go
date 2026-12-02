package pptx

import (
	"encoding/xml"
	"strings"
)

const themePartType = "application/vnd.openxmlformats-officedocument.theme+xml"

type previewThemeColor struct {
	XMLName xml.Name
	Value   string `xml:"val,attr"`
	Last    string `xml:"lastClr,attr"`
	Inner   string `xml:",innerxml"`
}

type previewThemeSlot struct {
	XMLName xml.Name
	Colors  []previewThemeColor `xml:",any"`
}

type previewTheme struct {
	XMLName  xml.Name `xml:"http://schemas.openxmlformats.org/drawingml/2006/main theme"`
	Elements []struct {
		Schemes []struct {
			Slots []previewThemeSlot `xml:",any"`
		} `xml:"http://schemas.openxmlformats.org/drawingml/2006/main clrScheme"`
	} `xml:"http://schemas.openxmlformats.org/drawingml/2006/main themeElements"`
}

type previewColorMap struct {
	Attrs []xml.Attr `xml:",any,attr"`
}

type previewColorMapOverride struct {
	Children []previewThemeColor `xml:",any"`
}

func usesMasterColors(overrides []previewColorMapOverride) bool {
	if len(overrides) == 0 {
		return true
	}
	if len(overrides) != 1 || len(overrides[0].Children) != 1 {
		return false
	}
	child := overrides[0].Children[0]
	return child.XMLName == (xml.Name{Space: drawingNS, Local: "masterClrMapping"}) && strings.TrimSpace(child.Inner) == ""
}

// Apply only color mappings explicitly recorded by the registered master.
// A non-RGB color may supply its own recorded sRGB fallback.
func (theme previewTheme) mappedColors(master []previewColorMap) map[string]string {
	if len(master) != 1 || len(theme.Elements) != 1 || len(theme.Elements[0].Schemes) != 1 {
		return nil
	}
	palette := map[string]string{}
	seenPalette := map[string]bool{}
	for _, slot := range theme.Elements[0].Schemes[0].Slots {
		if slot.XMLName.Space != drawingNS || !themePhysicalSlot(slot.XMLName.Local) || len(slot.Colors) != 1 {
			continue
		}
		if seenPalette[slot.XMLName.Local] {
			return nil
		}
		seenPalette[slot.XMLName.Local] = true
		color := slot.Colors[0]
		if color.XMLName.Space != drawingNS || strings.TrimSpace(color.Inner) != "" {
			continue
		}
		switch color.XMLName.Local {
		case "srgbClr":
			palette[slot.XMLName.Local] = previewRGB(color.Value)
		case "sysClr":
			palette[slot.XMLName.Local] = previewRGB(color.Last)
		}
	}
	result := make(map[string]string, len(palette)+4)
	for name, color := range palette {
		result[name] = color
	}
	seen := map[string]bool{}
	for _, attr := range master[0].Attrs {
		if attr.Name.Space != "" || !themeMappingSlot(attr.Name.Local) {
			continue
		}
		if seen[attr.Name.Local] || !themePhysicalSlot(attr.Value) {
			return nil
		}
		seen[attr.Name.Local] = true
		result[attr.Name.Local] = palette[attr.Value]
	}
	return result
}

func themeMappingSlot(name string) bool {
	switch name {
	case "bg1", "tx1", "bg2", "tx2":
		return true
	case "lt1", "lt2", "dk1", "dk2":
		return false
	default:
		return themePhysicalSlot(name)
	}
}

func themePhysicalSlot(name string) bool {
	switch name {
	case "lt1", "lt2", "dk1", "dk2", "accent1", "accent2", "accent3", "accent4", "accent5", "accent6", "hlink", "folHlink":
		return true
	default:
		return false
	}
}
