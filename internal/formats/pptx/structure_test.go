package pptx

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestSlideStructureAppendAndDeletePreserveOtherParts(t *testing.T) {
	source := bytes.Clone(starter)
	initial, original, _, err := readPackage(source)
	if err != nil || len(original) != 1 {
		t.Fatalf("open starter: %v, %#v", err, original)
	}
	appended, err := slideStructureCandidate(source, SlideStructureEdit{Append: true})
	if err != nil {
		t.Fatal(err)
	}
	updated, slides, _, err := readPackage(appended)
	if err != nil || len(slides) != 2 {
		t.Fatalf("append package: %v, %#v", err, slides)
	}
	if slides[0].name != original[0].name || slides[1].name == original[0].name ||
		len(slides[1].runs) != 1 || slides[1].runs[0].text != "새 슬라이드" ||
		len(slides[1].objects) != 1 {
		t.Fatalf("unexpected appended slide: %#v", slides[1])
	}
	structure, err := openSlideStructure(appended)
	if err != nil {
		t.Fatal(err)
	}
	originalLayout, err := structure.reusableLayout(slides[0].name, true)
	if err != nil {
		t.Fatal(err)
	}
	newLayout, err := structure.reusableLayout(slides[1].name, true)
	if err != nil || newLayout != originalLayout {
		t.Fatalf("unexpected layout %q, want %q, %v", newLayout, originalLayout, err)
	}
	if !bytes.Equal(source, starter) {
		t.Fatal("append modified the original input bytes")
	}
	changed := map[string]bool{structure.main: true, structure.mainRels: true, contentTypeFile: true}
	for _, entry := range initial.File {
		if changed[entry.Name] {
			continue
		}
		retained := entryByName(t, updated, entry.Name)
		if !bytes.Equal(rawPart(t, entry), rawPart(t, retained)) {
			t.Fatalf("append changed %s", entry.Name)
		}
	}

	deleted, err := slideStructureCandidate(appended, SlideStructureEdit{Delete: 2})
	if err != nil {
		t.Fatal(err)
	}
	cleaned, slides, _, err := readPackage(deleted)
	if err != nil || len(slides) != 1 || len(cleaned.File) != len(initial.File) {
		t.Fatalf("delete package: %v, %#v", err, slides)
	}
	for _, entry := range initial.File {
		retained := entryByName(t, cleaned, entry.Name)
		before, err := readPart(entry, 4<<20)
		if err != nil {
			t.Fatal(err)
		}
		after, err := readPart(retained, 4<<20)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("append+delete changed %s: %v", entry.Name, err)
		}
	}
}

func nativeCustomShowFixture(t *testing.T) ([]byte, string) {
	t.Helper()
	source := bytes.Clone(starter)
	for range 2 {
		var err error
		source, err = slideStructureCandidate(source, SlideStructureEdit{Append: true})
		if err != nil {
			t.Fatal(err)
		}
	}
	const show = `<p:custShowLst>
		<p:custShow name="Day &amp; night" id="13"><p:sldLst><p:sld r:id="rId3"/></p:sldLst></p:custShow>
		<p:custShow name="Repeat" id="14"><p:sldLst><p:sld xmlns:x="` + officeRelNS + `" x:id="rId3"/><p:sld r:id="rId3"/></p:sldLst></p:custShow>
	</p:custShowLst>`
	source = editStructureFixture(t, source, "ppt/presentation.xml", func(content string) string {
		return strings.Replace(content, "</p:presentation>", show+"</p:presentation>", 1)
	})
	source = editStructureFixture(t, source, "ppt/presProps.xml", func(content string) string {
		return strings.Replace(content, "</p:showPr>", `<p:custShow id="13"/></p:showPr>`, 1)
	})
	return source, show
}

func TestSlideStructurePreservesCustomShowMembership(t *testing.T) {
	source, show := nativeCustomShowFixture(t)
	if candidate, err := slideStructureCandidate(source, SlideStructureEdit{Delete: 1}); err == nil || !strings.Contains(err.Error(), "사용자 지정 쇼") || candidate != nil {
		t.Fatalf("deleting the referenced slide must fail: %v", err)
	}
	added, err := slideStructureCandidate(source, SlideStructureEdit{Append: true})
	if err != nil {
		t.Fatal(err)
	}
	result, err := slideStructureCandidate(added, SlideStructureEdit{Delete: 2})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := openSlideStructure(result)
	if err != nil || len(updated.slides) != 3 || !bytes.Contains(updated.presentation, []byte(show)) {
		t.Fatalf("custom show changed: %#v %v", updated, err)
	}
}

func TestSlideStructureRejectsAnUnreferencedDeletionThatShiftsANamedShow(t *testing.T) {
	source, _ := nativeCustomShowFixture(t)
	source = editStructureFixture(t, source, "ppt/presentation.xml", func(content string) string {
		return strings.ReplaceAll(strings.ReplaceAll(content, `<p:sld r:id="rId3"/>`, `<p:sld r:id="rIdFoloomSlide2"/>`), `x:id="rId3"`, `x:id="rIdFoloomSlide2"`)
	})
	source = editStructureFixture(t, source, "ppt/_rels/presentation.xml.rels", func(content string) string {
		return strings.Replace(content, `Target="/ppt/slides/slide2.xml"`, `Target="slides/slide2.xml"`, 1)
	})
	if _, err := slideStructureCandidate(source, SlideStructureEdit{Append: true}); err != nil {
		t.Fatalf("appending should retain the indexed position: %v", err)
	}
	if candidate, err := slideStructureCandidate(source, SlideStructureEdit{Delete: 1}); err == nil || !strings.Contains(err.Error(), "사용자 지정 쇼") || candidate != nil {
		t.Fatalf("deletion must preserve custom show positions: %v", err)
	}
}

func TestSlideStructureRejectsMissingUnsupportedOrReferencedSlides(t *testing.T) {
	appended, err := slideStructureCandidate(starter, SlideStructureEdit{Append: true})
	if err != nil {
		t.Fatal(err)
	}
	_, slides, _, err := readPackage(appended)
	if err != nil || len(slides) != 2 {
		t.Fatalf("append package: %v, %#v", err, slides)
	}
	for _, test := range []struct {
		name   string
		source []byte
		edit   SlideStructureEdit
		err    string
	}{
		{"last slide", starter, SlideStructureEdit{Delete: 1}, "마지막"},
		{"out of range", appended, SlideStructureEdit{Delete: 3}, "슬라이드 번호"},
		{"ambiguous action", appended, SlideStructureEdit{Append: true, Delete: 2}, "한 장"},
		{"missing action", appended, SlideStructureEdit{}, "한 장"},
		{"inbound from another slide", addFixtureRelationship(t, appended, slides[0].name, "slide", "/"+slides[1].name),
			SlideStructureEdit{Delete: 2}, "참조"},
		{"outbound media", addFixtureRelationship(t, appended, slides[1].name, "image", "/ppt/media/linked.png"),
			SlideStructureEdit{Delete: 2}, "개체"},
		{"section", editStructureFixture(t, appended, "ppt/presentation.xml", func(content string) string {
			extra := `<p:extLst><p:ext uri="sections"><p14:sectionLst xmlns:p14="http://schemas.microsoft.com/office/powerpoint/2010/main"/></p:ext></p:extLst>`
			return strings.Replace(content, "</p:presentation>", extra+"</p:presentation>", 1)
		}), SlideStructureEdit{Append: true}, "구역"},
		{"missing layout", editStructureFixture(t, starter, partRelationshipsName(slides[0].name), func(content string) string {
			return strings.Replace(content, "/slideLayout", "/unsupported", 1)
		}), SlideStructureEdit{Append: true}, "레이아웃"},
	} {
		t.Run(test.name, func(t *testing.T) {
			before := bytes.Clone(test.source)
			result, err := slideStructureCandidate(test.source, test.edit)
			if err == nil || !strings.Contains(err.Error(), test.err) || result != nil {
				t.Fatalf("unexpected candidate: %d bytes, %v", len(result), err)
			}
			if !bytes.Equal(before, test.source) {
				t.Fatal("rejected action changed original input")
			}
		})
	}
}

func TestSlideStructureAppendAvoidsAlreadyReferencedPaths(t *testing.T) {
	const reserved = "ppt/slides/slide2.xml"
	source := addFixtureRelationship(t, starter, "ppt/slides/slide1.xml", "slide", "/"+reserved)
	appended, err := slideStructureCandidate(source, SlideStructureEdit{Append: true})
	if err != nil {
		t.Fatal(err)
	}
	_, slides, _, err := readPackage(appended)
	if err != nil || len(slides) != 2 || slides[1].name == reserved {
		t.Fatalf("reserved path reused: %#v, %v", slides, err)
	}
}

func addFixtureRelationship(t *testing.T, source []byte, owner, kind, target string) []byte {
	t.Helper()
	return editStructureFixture(t, source, partRelationshipsName(owner), func(content string) string {
		relation := `<Relationship Id="rIdFixture" Type="` + officeRelNS + `/` + kind + `" Target="` + target + `"/>`
		return strings.Replace(content, "</Relationships>", relation+"</Relationships>", 1)
	})
}

func editStructureFixture(t *testing.T, source []byte, name string, edit func(string) string) []byte {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(source), int64(len(source)))
	if err != nil {
		t.Fatal(err)
	}
	part, err := readPart(entryByName(t, archive, name), 4<<20)
	if err != nil {
		t.Fatal(err)
	}
	updated := edit(string(part))
	if updated == string(part) {
		t.Fatalf("fixture part %s did not change", name)
	}
	result, err := rewrite(source, map[string][]textRun{name: {{start: 0, end: len(part), text: updated, raw: true}}})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func entryByName(t *testing.T, archive *zip.Reader, name string) *zip.File {
	t.Helper()
	for _, entry := range archive.File {
		if entry.Name == name {
			return entry
		}
	}
	t.Fatalf("missing package part %q", name)
	return nil
}

func TestSlideStructureKeepsOptionalSlideCountInSync(t *testing.T) {
	const propertyName = "docProps/app.xml"
	source := editStructureFixture(t, starter, propertyName, func(content string) string {
		return strings.Replace(content, "</Properties>", "<Slides>1</Slides></Properties>", 1)
	})
	appended, err := slideStructureCandidate(source, SlideStructureEdit{Append: true})
	if err != nil {
		t.Fatal(err)
	}
	removed, err := slideStructureCandidate(appended, SlideStructureEdit{Delete: 1})
	if err != nil {
		t.Fatal(err)
	}
	for i, data := range [][]byte{removed, appended} {
		archive, _, _, err := readPackage(data)
		if err != nil {
			t.Fatal(err)
		}
		content, err := readPart(entryByName(t, archive, propertyName), 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		want := ">" + string(rune('1'+i)) + "</Slides>"
		if !strings.Contains(string(content), want) {
			t.Fatalf("slide count did not update: %s", content)
		}
	}
}
