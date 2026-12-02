package pptx

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

const deletionNotesPart = "ppt/notesSlides/deletion.xml"
const retainedDeletionNotesPart = "ppt/notesSlides/retained.xml"
const deletionPicturePart = "ppt/media/deletion.png"

func deletionWithImageAndNotesFixture(t *testing.T) []byte {
	t.Helper()
	source, err := slideStructureCandidate(starter, SlideStructureEdit{Append: true})
	if err != nil {
		t.Fatal(err)
	}
	state, err := openSlideStructure(source)
	if err != nil {
		t.Fatal(err)
	}
	source = editStructureFixture(t, source, state.properties, func(content string) string {
		return strings.Replace(content, "</Properties>", "<Notes>2</Notes><Slides>2</Slides></Properties>", 1)
	})
	first, second := state.slides[0].name, state.slides[1].name
	source = addFixtureRelationship(t, source, first, "image", "/"+deletionPicturePart)
	source = addFixtureRelationship(t, source, second, "image", "../media/deletion.png")
	const notes = `<p:notes xmlns:p="` + presentationNS + `" xmlns:a="` + drawingNS + `"><p:cSld><p:spTree><p:sp><p:nvSpPr><p:nvPr><p:ph type="body"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>Speaker witness</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:notes>`
	var pixels, targetPixels bytes.Buffer
	picture := image.NewRGBA(image.Rect(0, 0, 4, 2))
	if err := png.Encode(&pixels, picture); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&targetPixels, picture, nil); err != nil {
		t.Fatal(err)
	}
	const targetJPEG = "ppt/media/only-target.jpeg"
	source = editStructureFixture(t, source, partRelationshipsName(second), func(content string) string {
		return strings.Replace(content, "</Relationships>", `<Relationship Id="rIdTargetJPEG" Type="`+officeRelNS+`/image" Target="/`+targetJPEG+`"/></Relationships>`, 1)
	})
	plan := structureParts{
		added: []structurePart{{deletionPicturePart, pixels.Bytes()}, {targetJPEG, targetPixels.Bytes()}},
	}
	var types strings.Builder
	for _, pair := range []struct{ slide, note string }{{first, retainedDeletionNotesPart}, {second, deletionNotesPart}} {
		source = editStructureFixture(t, source, partRelationshipsName(pair.slide), func(content string) string {
			return strings.Replace(content, "</Relationships>", `<Relationship Id="rIdSlideNotes" Type="`+officeRelNS+`/notesSlide" Target="/`+pair.note+`"/></Relationships>`, 1)
		})
		plan.added = append(plan.added, structurePart{pair.note, []byte(notes)}, structurePart{partRelationshipsName(pair.note),
			[]byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="rIdSlide" Type="` + officeRelNS + `/slide" Target="/` + pair.slide + `"/></Relationships>`)})
		types.WriteString(`<Override PartName="/` + pair.note + `" ContentType="` + notesSlidePartType + `"/>`)
	}
	types.WriteString(`<Override PartName="/` + targetJPEG + `" ContentType="image/jpeg"/>`)
	source = editStructureFixture(t, source, contentTypeFile, func(content string) string {
		if !strings.Contains(content, `Extension="png"`) {
			types.WriteString(`<Default Extension="png" ContentType="image/png"/>`)
		}
		return strings.Replace(content, "</Types>", types.String()+"</Types>", 1)
	})
	archive, _, _, err := readPackage(source)
	if err != nil {
		t.Fatal(err)
	}
	source, err = writeStructureParts(archive, plan)
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func TestSlideStructureDeletesExclusiveNotesAndRetainsImageParts(t *testing.T) {
	source := deletionWithImageAndNotesFixture(t)
	before, err := openSlideStructure(source)
	if err != nil {
		t.Fatal(err)
	}
	target := before.slides[1].name
	for _, variant := range []struct{ old, replacement, count string }{
		{count: "1"},
		{"Speaker witness", " ", "2"},
		{`<p:ph type="body"/>`, "", "1"},
		{`<p:ph type="body"/>`, `<p:ph type="sldNum"/>`, "2"},
	} {
		input := source
		if variant.old != "" {
			input = editStructureFixture(t, source, deletionNotesPart, func(content string) string {
				return strings.Replace(content, variant.old, variant.replacement, 1)
			})
		}
		deleted, err := slideStructureCandidate(input, SlideStructureEdit{Delete: 2})
		if err != nil {
			t.Fatal(err)
		}
		after, err := openSlideStructure(deleted)
		if err != nil || len(after.slides) != 1 || after.slides[0].notes.name != retainedDeletionNotesPart {
			t.Fatalf("lost independent slide notes: %v", err)
		}
		removed := map[string]bool{target: true, partRelationshipsName(target): true, deletionNotesPart: true, partRelationshipsName(deletionNotesPart): true}
		changed := map[string]bool{before.main: true, before.mainRels: true, contentTypeFile: true, before.properties: true}
		for name, original := range before.parts {
			retained := after.parts[name]
			switch {
			case removed[name]:
				if retained != nil {
					t.Fatalf("deleted part %s still exists", name)
				}
			case !changed[name]:
				if retained == nil || !bytes.Equal(rawPart(t, original), rawPart(t, retained)) {
					t.Errorf("unrelated part %s changed", name)
				}
			}
		}
		if bytes.Contains(after.contentTypes, []byte(`PartName="/`+deletionNotesPart+`"`)) {
			t.Fatal("deleted notes override is still registered")
		}
		properties, err := readPart(after.parts[after.properties], 1<<20)
		if err != nil || !bytes.Contains(properties, []byte(">"+variant.count+"</Notes>")) || !bytes.Contains(properties, []byte(">1</Slides>")) {
			t.Fatalf("inaccurate extended properties: %s (%v)", properties, err)
		}
	}
}

func TestSlideStructureRejectsUnverifiedSlideMediaAndNotes(t *testing.T) {
	source := deletionWithImageAndNotesFixture(t)
	state, err := openSlideStructure(source)
	if err != nil {
		t.Fatal(err)
	}
	first, second := state.slides[0].name, state.slides[1].name
	for _, test := range []struct{ name, part, old, new string }{
		{"shared notes", partRelationshipsName(first), retainedDeletionNotesPart, deletionNotesPart},
		{"mismatched notes backlink", partRelationshipsName(deletionNotesPart), second, first},
		{"notes relationship to a picture", partRelationshipsName(deletionNotesPart), "</Relationships>", `<Relationship Id="rIdUnexpected" Type="` + officeRelNS + `/image" Target="/` + deletionPicturePart + `"/></Relationships>`},
		{"wrong note content type", contentTypeFile, `PartName="/` + deletionNotesPart + `" ContentType="` + notesSlidePartType, `PartName="/` + deletionNotesPart + `" ContentType="application/xml`},
		{"external image", partRelationshipsName(second), `Target="../media/deletion.png"`, `Target="https://example.invalid/image.png" TargetMode="External"`},
		{"incorrect picture type", contentTypeFile, `PartName="/ppt/media/only-target.jpeg" ContentType="image/jpeg"`, `PartName="/ppt/media/only-target.jpeg" ContentType="image/png"`},
		{"inbound slide link from other notes", partRelationshipsName(retainedDeletionNotesPart), first, second},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := editStructureFixture(t, source, test.part, func(content string) string {
				return strings.Replace(content, test.old, test.new, 1)
			})
			if result, err := slideStructureCandidate(input, SlideStructureEdit{Delete: 2}); err == nil || result != nil {
				t.Fatalf("invalid relation was accepted: %v", err)
			}
		})
	}
}
