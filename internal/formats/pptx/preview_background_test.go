package pptx

import "testing"

func TestDirectSlideBackgroundRequiresPlainSRGB(t *testing.T) {
	deck := func(color string) []byte {
		return []byte(`<p:sld xmlns:p="` + presentationNS + `" xmlns:a="` + drawingNS + `"><p:cSld><p:bg><p:bgPr><a:solidFill>` +
			color + `</a:solidFill></p:bgPr></p:bg></p:cSld></p:sld>`)
	}
	for _, test := range []struct{ color, expected string }{
		{`<a:srgbClr val="dfEEfa"/>`, "#DFEEFA"},
		{`<a:srgbClr val="D FFFA"/>`, ""},
		{`<a:srgbClr val="DFEEFA"><a:alpha val="20000"/></a:srgbClr>`, ""},
		{`<a:schemeClr val="accent1"/>`, ""},
	} {
		if got := directSlideBackground(deck(test.color)); got != test.expected {
			t.Errorf("%s: got %q, want %q", test.color, got, test.expected)
		}
	}
}
