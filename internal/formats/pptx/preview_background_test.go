package pptx

import (
	"bytes"
	"testing"
)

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
		if got := slideBackground(deck(test.color)).color; got != test.expected {
			t.Errorf("%s: got %q, want %q", test.color, got, test.expected)
		}
	}
}

func TestInheritedBackgroundUsesRegisteredLayoutAndMaster(t *testing.T) {
	source, err := slideStructureCandidate(twoLayouts(t), SlideStructureEdit{Append: true, Layout: 2})
	if err != nil {
		t.Fatal(err)
	}
	archive, slides, _, err := readPackage(source)
	if err != nil || len(slides) != 2 {
		t.Fatalf("prepare two slides: %v", err)
	}
	if slides[0].background != "" || slides[1].background != "#A34AB8" {
		t.Fatalf("layout color did not apply only to its slide: %+v %+v", slides[0], slides[1])
	}
	const master = "ppt/slideMasters/slideMaster1.xml"
	const canvas = "<p:cSld>"
	for _, check := range []struct {
		name, direct, result string
	}{
		{"inherited", "", "#E4F1EA"},
		{"slide override", `<p:bg><p:bgPr><a:solidFill><a:srgbClr val="112233"/></a:solidFill></p:bgPr></p:bg>`, "#112233"},
		{"unsupported slide override", `<p:bg><p:bgPr><a:gradFill/></p:bgPr></p:bg>`, ""},
	} {
		t.Run(check.name, func(t *testing.T) {
			masterXML, err := readPart(entryByName(t, archive, master), 2<<20)
			if err != nil {
				t.Fatal(err)
			}
			slideXML, err := readPart(entryByName(t, archive, slides[0].name), 2<<20)
			if err != nil {
				t.Fatal(err)
			}
			masterUpdated := bytes.Replace(masterXML, []byte(canvas), []byte(canvas+`<p:bg><p:bgPr><a:solidFill><a:srgbClr val="E4F1EA"/></a:solidFill></p:bgPr></p:bg>`), 1)
			slideUpdated := bytes.Replace(slideXML, []byte(canvas), []byte(canvas+check.direct), 1)
			updated, err := writeStructureParts(archive, structureParts{changes: map[string][]byte{
				master: masterUpdated, slides[0].name: slideUpdated,
			}})
			if err != nil {
				t.Fatal(err)
			}
			_, actual, _, err := readPackage(updated)
			if err != nil || actual[0].background != check.result || actual[1].background != "#A34AB8" {
				t.Fatalf("background precedence: %v / %+v", err, actual)
			}
			if check.direct != "" && actual[0].canChangeLayout {
				t.Fatal("direct background became eligible to change layout")
			}
		})
	}
}
