package pptx

import (
	"archive/zip"
	"bytes"
	"io"
	"reflect"
	"strings"
	"testing"
)

const firstSlideID = `<p:sldId id="0302" r:id='first' />`
const secondSlideID = `<p:sldId r:id="second" id="297"><p:extLst><p:ext uri="fixture"><fixture:keep xmlns:fixture="urn:foloom:test" value="A &amp; B"/></p:ext></p:extLst></p:sldId>`
const identitySeparator = "\n<!-- Keep this comment in its original position -->\t"
const reorderMain = "ppt/deck.xml"

func TestSlideOrderChangesOnlyPresentationListOrder(t *testing.T) {
	initial := reorderFixture(t, firstSlideID, secondSlideID, "", `<p:sldAll/>`)
	originalZip, originalSlides, _, err := readPackage(initial)
	if err != nil {
		t.Fatal(err)
	}
	if len(originalSlides) != 2 || originalSlides[0].name != "ppt/slides/first.xml" ||
		originalSlides[1].name != "ppt/slides/second.xml" {
		t.Fatalf("unexpected first order: %#v", originalSlides)
	}
	part, edits, err := slideOrderPatch(initial, []int{2, 1})
	if err != nil || part != reorderMain || len(edits) != 2 {
		t.Fatalf("patch = %q, %#v, %v", part, edits, err)
	}
	candidate, err := rewrite(initial, map[string][]textRun{part: edits})
	if err != nil {
		t.Fatal(err)
	}
	candidateZip, reorderedSlides, _, err := readPackage(candidate)
	if err != nil {
		t.Fatal(err)
	}
	if len(reorderedSlides) != 2 || reorderedSlides[0].name != "ppt/slides/second.xml" ||
		reorderedSlides[1].name != "ppt/slides/first.xml" ||
		reorderedSlides[0].runs[0].text != "슬라이드 둘" || reorderedSlides[1].runs[0].text != "Slide one" {
		t.Fatalf("unexpected reordered slides: %#v", reorderedSlides)
	}
	for index, file := range originalZip.File {
		reordered := candidateZip.File[index]
		if file.Name != reordered.Name {
			t.Fatalf("part order changed: %s -> %s", file.Name, reordered.Name)
		}
		if file.Name == part {
			main, err := readPart(reordered, 4<<20)
			want := presentationXML(secondSlideID, firstSlideID, "")
			if err != nil || string(main) != want {
				t.Fatalf("main part changed outside its slide IDs: %v\n%s\n%s", err, main, want)
			}
			continue
		}
		if !reflect.DeepEqual(file.FileHeader, reordered.FileHeader) ||
			!bytes.Equal(rawPart(t, file), rawPart(t, reordered)) {
			t.Fatalf("unrelated package data or metadata changed for %s", file.Name)
		}
	}
}

func TestSlideOrderPreservesNamedShowsIncludingActiveSelection(t *testing.T) {
	source, show := nativeCustomShowFixture(t)
	part, edits, err := slideOrderPatch(source, []int{1, 3, 2})
	if err != nil || len(edits) != 2 {
		t.Fatalf("expected safe reordering, got %d edits: %v", len(edits), err)
	}
	if _, edits, err := slideOrderPatch(source, []int{2, 1, 3}); err == nil || !strings.Contains(err.Error(), "사용자 지정 쇼") || len(edits) != 0 {
		t.Fatalf("custom show slide must stay at its indexed position, got %d edits: %v", len(edits), err)
	}
	candidate, err := rewrite(source, map[string][]textRun{part: edits})
	if err != nil {
		t.Fatal(err)
	}
	before, original, _, err := readPackage(source)
	if err != nil {
		t.Fatal(err)
	}
	after, slides, _, err := readPackage(candidate)
	if err != nil || len(slides) != 3 || slides[0].name != original[0].name || slides[1].name != original[2].name {
		t.Fatalf("unexpected main order: %#v %v", slides, err)
	}
	content, err := readPart(entryByName(t, after, part), 2<<20)
	if err != nil || !bytes.Contains(content, []byte(show)) {
		t.Fatalf("custom shows changed: %s %v", content, err)
	}
	for _, original := range before.File {
		if original.Name != part && !bytes.Equal(rawPart(t, original), rawPart(t, entryByName(t, after, original.Name))) {
			t.Fatalf("unrelated part changed: %s", original.Name)
		}
	}
}

func TestSlideOrderRequiresExactPermutation(t *testing.T) {
	initial := reorderFixture(t, firstSlideID, secondSlideID, "", "")
	for _, order := range [][]int{nil, {2}, {1, 1}, {2, 3}, {0, 2}, {1, 2, 3}} {
		if _, edits, err := slideOrderPatch(initial, order); err == nil || len(edits) != 0 {
			t.Fatalf("unexpected patch for %v: %#v, %v", order, edits, err)
		}
	}
	if _, edits, err := slideOrderPatch(initial, []int{1, 2}); err != nil || len(edits) != 0 {
		t.Fatalf("identity order should be a no-op: %#v, %v", edits, err)
	}
}

func TestSlideOrderDeclinesSectionsMalformedCustomShowsAndRanges(t *testing.T) {
	for _, test := range []struct {
		name         string
		presentation string
		show         string
	}{
		{name: "section", presentation: `<p:extLst><p:ext uri="section"><p14:sectionLst xmlns:p14="http://schemas.microsoft.com/office/powerpoint/2010/main"/></p:ext></p:extLst>`},
		{name: "custom show list", presentation: `<p:custShowLst><p:custShow name="Named deck" id="0"/></p:custShowLst>`},
		{name: "range", show: `<p:sldRg st="1" end="2"/>`},
		{name: "selected custom show without a definition", show: `<p:custShow id="0"/>`},
		{name: "unknown slide in custom show", presentation: `<p:custShowLst><p:custShow name="Missing slide" id="0"><p:sldLst><p:sld r:id="master"/></p:sldLst></p:custShow></p:custShowLst>`},
		{name: "duplicate relationship attribute", presentation: `<p:custShowLst><p:custShow name="Ambiguous slide" id="0"><p:sldLst><p:sld r:id="first" r:id="second"/></p:sldLst></p:custShow></p:custShowLst>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			initial := reorderFixture(t, firstSlideID, secondSlideID, test.presentation, test.show)
			if _, edits, err := slideOrderPatch(initial, []int{2, 1}); err == nil || len(edits) != 0 {
				t.Fatalf("unexpected patch: %#v, %v", edits, err)
			}
		})
	}
}

func TestSlideOrderRejectsMalformedIdentities(t *testing.T) {
	for _, second := range []string{
		strings.Replace(secondSlideID, `id="297"`, `id="302"`, 1),
		strings.Replace(secondSlideID, `id="297"`, `id="0"`, 1),
		strings.Replace(secondSlideID, `id="297"`, `id="297" id="298"`, 1),
		strings.Replace(secondSlideID, `r:id="second"`, `r:id="first"`, 1),
		`<p:extra/>` + secondSlideID,
	} {
		initial := reorderFixture(t, firstSlideID, second, "", "")
		if _, edits, err := slideOrderPatch(initial, []int{2, 1}); err == nil || len(edits) != 0 {
			t.Fatalf("unexpected patch for %s: %#v, %v", second, edits, err)
		}
	}
}

func presentationXML(first, second, extra string) string {
	return `<p:presentation xmlns:p="` + presentationNS + `" xmlns:r="` + officeRelNS + `">\n` +
		`<p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="master"/></p:sldMasterIdLst>` +
		`<p:sldIdLst>` + first + identitySeparator + second + `</p:sldIdLst>` +
		extra + `<p:sldSz cx="100" cy="80"/><p:notesSz cx="80" cy="100"/></p:presentation>`
}

func reorderFixture(t *testing.T, first, second, extra, show string) []byte {
	t.Helper()
	const pkgRelNS = "http://schemas.openxmlformats.org/package/2006/relationships"
	const contentTypesNS = "http://schemas.openxmlformats.org/package/2006/content-types"
	relationshipEntry := func(id, kind, target string) string {
		return `<Relationship Id="` + id + `" Type="` + officeRelNS + `/` + kind + `" Target="` + target + `"/>`
	}
	relationshipsXML := func(rel ...string) string {
		return `<Relationships xmlns="` + pkgRelNS + `">` + strings.Join(rel, "") + `</Relationships>`
	}
	slideXML := func(text string) string {
		return `<p:sld xmlns:p="` + presentationNS + `" xmlns:a="` + drawingNS +
			`"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>` + text + `</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`
	}
	notesXML := `<p:notes xmlns:p="` + presentationNS + `"><p:cSld/></p:notes>`
	entries := []struct{ name, content string }{
		{"[Content_Types].xml", `<Types xmlns="` + contentTypesNS + `"><Override PartName="/` + reorderMain + `" ContentType="` + partType + `"/></Types>`},
		{"_rels/.rels", relationshipsXML(relationshipEntry("deck", "officeDocument", reorderMain))},
		{reorderMain, presentationXML(first, second, extra)},
		{"ppt/_rels/deck.xml.rels", relationshipsXML(
			relationshipEntry("second", "slide", "slides/second.xml"),
			relationshipEntry("first", "slide", "slides/first.xml"),
			relationshipEntry("master", "slideMaster", "slideMasters/master.xml"),
			relationshipEntry("props", "presProps", "options.xml"),
		)},
		{"ppt/slides/first.xml", slideXML("Slide one")},
		{"ppt/slides/second.xml", slideXML("슬라이드 둘")},
		{"ppt/slides/_rels/second.xml.rels", relationshipsXML(relationshipEntry("notes", "notesSlide", "../notesSlides/notes.xml"))},
		{"ppt/notesSlides/notes.xml", notesXML},
		{"ppt/slideMasters/master.xml", `<p:sldMaster xmlns:p="` + presentationNS + `"/>`},
		{"ppt/options.xml", `<p:presentationPr xmlns:p="` + presentationNS + `"><p:showPr>` + show + `</p:showPr></p:presentationPr>`},
	}
	var deck bytes.Buffer
	archive := zip.NewWriter(&deck)
	for _, entry := range entries {
		part, err := archive.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, entry.content); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return deck.Bytes()
}

func rawPart(t *testing.T, file *zip.File) []byte {
	t.Helper()
	content, err := file.OpenRaw()
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(content)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
