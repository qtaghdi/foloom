package docx

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestImportedPictureOffsetsPreserveNativeFrame(t *testing.T) {
	ctx := context.Background()
	s, filename := withDocument(t, bodyXML(`<w:p/><w:p><w:r><w:t>Following text</w:t></w:r></w:p>`))
	var media bytes.Buffer
	if err := png.Encode(&media, image.NewRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	initial := mustSnapshot(t, s)
	inserted, err := s.Apply(ctx, ApplyInput{SessionID: initial.ID, BaseRevision: initial.Revision, Operations: []Operation{
		{Type: "update_image", TargetID: initial.Blocks[0].ID, Image: &ImageEdit{
			Action: "insert", Base64: base64.StdEncoding.EncodeToString(media.Bytes()), WidthEMU: 1828800, Alt: "Existing picture",
		}},
	}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	horizontal, vertical := 635000, 317500
	_, err = s.Apply(ctx, ApplyInput{SessionID: inserted.ID, BaseRevision: inserted.Revision, Operations: []Operation{
		{Type: "update_image", TargetID: inserted.Blocks[0].Paragraph.Runs[0].ID, Image: &ImageEdit{
			Action: "set_placement", Placement: "floating_offset", HorizontalOffsetEMU: &horizontal, VerticalOffsetEMU: &vertical,
		}},
	}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	writer := strings.NewReplacer(
		`<w:p><di:r`, `<w:p><w:pPr><w:pStyle w:val="Normal"/><w:autoSpaceDE w:val="false"/><w:bidi w:val="0"/><w:rPr/></w:pPr><di:r`,
		`distT="317500"`, `distT="316865"`,
		`relativeHeight="0"`, `relativeHeight="2"`,
		`layoutInCell="1"`, `layoutInCell="0"`,
		`<wp:wrapTopAndBottom/>`, `<wp:effectExtent l="0" t="0" r="0" b="0"/><wp:wrapTopAndBottom/>`,
		`</pic:spPr>`, `<a:noFill/></pic:spPr>`,
	).Replace(string(s.pkg.document))
	rewritePackage(t, filename, func(name string, data []byte) []byte {
		if name == "word/document.xml" {
			return []byte(writer)
		}
		return data
	}, nil)
	s, err = Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	original := fileBytes(t, filename)
	before := s.pkg
	base := mustSnapshot(t, s)
	run := base.Blocks[0].Paragraph.Runs[0]
	info := run.Picture
	if info == nil || !info.Preview || !info.ImportedAnchor || !info.RestoreInline || info.VerticalOffsetLimitEMU == nil ||
		info.HorizontalOffsetEMU == nil || *info.HorizontalOffsetEMU != horizontal || info.VerticalOffsetEMU == nil || *info.VerticalOffsetEMU != vertical {
		t.Fatalf("unexpected imported anchor preview: %+v", info)
	}
	save := func(edit ImageEdit) (Snapshot, error) {
		return s.Apply(ctx, ApplyInput{SessionID: base.ID, BaseRevision: base.Revision, Operations: []Operation{{Type: "update_image", TargetID: run.ID, Image: &edit}}}, "human")
	}
	updated := 1270000
	outside := *info.OffsetLimitEMU + 1
	outsideY := *info.VerticalOffsetLimitEMU + 1
	for _, edit := range []ImageEdit{
		{Action: "set_placement", Placement: "inline", HorizontalOffsetEMU: &horizontal},
		{Action: "set_placement", Placement: "floating_center"},
		{Action: "set_placement", Placement: "floating_offset", HorizontalOffsetEMU: &horizontal},
		{Action: "set_placement", Placement: "floating_offset", HorizontalOffsetEMU: &outside},
		{Action: "set_placement", Placement: "floating_offset", HorizontalOffsetEMU: &updated, VerticalOffsetEMU: &outsideY},
	} {
		if _, err := save(edit); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
			t.Fatalf("unsupported imported anchor operation wrote data: %+v", edit)
		}
	}
	edit := ImageEdit{Action: "set_placement", Placement: "floating_offset", HorizontalOffsetEMU: &updated}
	after, err := save(edit)
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != base.Revision+1 || mustSnapshot(t, s).History.Undo != 1 ||
		string(s.pkg.document) != strings.Replace(writer, `>635000</wp:posOffset>`, `>1270000</wp:posOffset>`, 1) {
		t.Fatal("horizontal edit affected the native frame beyond the target coordinate")
	}
	for _, part := range before.parts {
		if part.header.Name != "word/document.xml" && !bytes.Equal(part.data, s.pkg.partData(part.header.Name, nil)) {
			t.Fatalf("unrelated package part changed: %s", part.header.Name)
		}
	}
	committed := fileBytes(t, filename)
	if _, err := save(edit); err == nil || !bytes.Equal(committed, fileBytes(t, filename)) {
		t.Fatal("stale imported anchor edit was accepted")
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	info = mustSnapshot(t, reopened).Blocks[0].Paragraph.Runs[0].Picture
	if info == nil || !info.ImportedAnchor || *info.HorizontalOffsetEMU != updated || *info.VerticalOffsetEMU != vertical {
		t.Fatalf("reopening lost the imported anchor: %+v", info)
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo failed to restore the original imported file")
	}

	verticalOnly := func(session *Session, x, y int) (Snapshot, error) {
		current := mustSnapshot(t, session)
		run := current.Blocks[0].Paragraph.Runs[0]
		return session.Apply(ctx, ApplyInput{SessionID: current.ID, BaseRevision: current.Revision, Operations: []Operation{
			{Type: "update_image", TargetID: run.ID, Image: &ImageEdit{
				Action: "set_placement", Placement: "floating_offset", HorizontalOffsetEMU: &x, VerticalOffsetEMU: &y,
			}},
		}}, "human")
	}
	checkCoordinates := func(snapshot Snapshot, x, y int, reserve string) {
		t.Helper()
		picture := snapshot.Blocks[0].Paragraph.Runs[0].Picture
		if picture == nil || !picture.ImportedAnchor || picture.HorizontalOffsetEMU == nil || picture.VerticalOffsetEMU == nil ||
			*picture.HorizontalOffsetEMU != x || *picture.VerticalOffsetEMU != y {
			t.Fatalf("unexpected imported picture after edit: %+v", picture)
		}
		raw := string(reopened.pkg.document)
		if !strings.Contains(raw, `distT="`+reserve+`"`) || !strings.Contains(raw, `<wp:wrapTopAndBottom/>`) ||
			!strings.Contains(raw, `relativeHeight="2"`) || !strings.Contains(raw, `layoutInCell="0"`) ||
			!strings.Contains(raw, `<a:noFill/>`) || !strings.Contains(raw, `Following text`) {
			t.Fatal("vertical edit changed Writer's frame metadata, geometry, or surrounding text")
		}
		for _, part := range before.parts {
			if part.header.Name != "word/document.xml" && !bytes.Equal(part.data, reopened.pkg.partData(part.header.Name, nil)) {
				t.Fatalf("vertical edit changed unrelated package part: %s", part.header.Name)
			}
		}
	}
	after, err = verticalOnly(reopened, horizontal, 571500)
	if err != nil {
		t.Fatal(err)
	}
	checkCoordinates(after, horizontal, 571500, "570865")
	after, err = verticalOnly(reopened, updated, 0)
	if err != nil {
		t.Fatal(err)
	}
	checkCoordinates(after, updated, 0, "0")
	historyRestore(t, reopened, "undo")
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("vertical edits did not restore original bytes on undo")
	}

	assertImportedPictureRestoresInline(t, reopened, filename)
	assertRangeProtectsImportedInline(t, filename, writer)

	for name, raw := range map[string]string{
		"page-relative":        strings.Replace(writer, `relativeFrom="column"`, `relativeFrom="page"`, 1),
		"unsupported wrap":     strings.Replace(writer, `<wp:wrapTopAndBottom/>`, `<wp:wrapSquare wrapText="bothSides"/>`, 1),
		"behind text":          strings.Replace(writer, `behindDoc="0"`, `behindDoc="1"`, 1),
		"nonzero effect":       strings.Replace(writer, `<wp:effectExtent l="0"`, `<wp:effectExtent l="7000"`, 1),
		"unsupported rotation": strings.Replace(writer, `<a:xfrm>`, `<a:xfrm rot="5400000">`, 1),
		"multiple columns":     strings.Replace(writer, `</w:body>`, `<w:sectPr><w:cols w:num="2"/></w:sectPr></w:body>`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			_, targets, _, err := inspect([]byte(raw), "imported", 1)
			if err != nil {
				t.Fatal(err)
			}
			for _, target := range targets {
				if target.importedPictureOffset != nil {
					t.Fatal("unsafe anchor exposed a writable offset")
				}
			}
		})
	}
}

func TestImportedSquarePictureChangesOnlyAlignmentAndWrapText(t *testing.T) {
	ctx := context.Background()
	s, filename := withDocument(t, bodyXML(`<w:p/><w:p><w:r><w:t>Following text</w:t></w:r></w:p>`))
	var media bytes.Buffer
	if err := png.Encode(&media, image.NewRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	initial := mustSnapshot(t, s)
	inserted, err := s.Apply(ctx, ApplyInput{SessionID: initial.ID, BaseRevision: initial.Revision, Operations: []Operation{
		{Type: "update_image", TargetID: initial.Blocks[0].ID, Image: &ImageEdit{
			Action: "insert", Base64: base64.StdEncoding.EncodeToString(media.Bytes()), WidthEMU: 1828800, Alt: "Existing square picture",
		}},
	}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	apply := func(snapshot Snapshot, placement string) (Snapshot, error) {
		return s.Apply(ctx, ApplyInput{SessionID: snapshot.ID, BaseRevision: snapshot.Revision, Operations: []Operation{
			{Type: "update_image", TargetID: snapshot.Blocks[0].Paragraph.Runs[0].ID, Image: &ImageEdit{Action: "set_placement", Placement: placement}},
		}}, "human")
	}
	if _, err := apply(inserted, "square_left"); err != nil {
		t.Fatal(err)
	}
	const writerCrop = `<a:srcRect l="25000" t="2500" r="10000" b="5000"/>`
	writerProperties := `<w:pPr><w:pStyle w:val="Normal"/><w:autoSpaceDE w:val="false"/><w:bidi w:val="0"/><w:rPr/></w:pPr>`
	writer := strings.NewReplacer(
		`<w:p>`, `<w:p>`+writerProperties,
		`>0</wp:posOffset>`, `>635</wp:posOffset>`,
		`relativeHeight="0"`, `relativeHeight="2"`,
		`layoutInCell="1"`, `layoutInCell="0"`,
		`<wp:wrapSquare`, `<wp:effectExtent l="0" t="0" r="0" b="0"/><wp:wrapSquare`,
		`</pic:spPr>`, `<a:noFill/></pic:spPr>`,
		`<a:stretch>`, writerCrop+`<a:stretch>`,
	).Replace(string(s.pkg.document))
	rewritePackage(t, filename, func(name string, data []byte) []byte {
		if name == "word/document.xml" {
			return []byte(writer)
		}
		return data
	}, nil)
	s, err = Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	original := fileBytes(t, filename)
	parts := s.pkg
	base := mustSnapshot(t, s)
	assertPlacement := func(snapshot Snapshot, placement string) {
		t.Helper()
		info := snapshot.Blocks[0].Paragraph.Runs[0].Picture
		if info == nil || !info.Preview || !info.ImportedAnchor || !info.RestoreInline || !info.SquareWrap || info.Placement != placement ||
			info.OffsetLimitEMU != nil || info.Alt != "Existing square picture" ||
			info.Crop == nil || *info.Crop != (ImageCrop{Left: 25000, Top: 2500, Right: 10000, Bottom: 5000}) {
			t.Fatalf("unexpected imported square picture: %+v", info)
		}
	}
	assertPlacement(base, "square_left")
	if !base.Blocks[1].Paragraph.StructureEditable {
		t.Fatal("Writer's explicitly disabled autoSpaceDE prevented browser text flow")
	}
	for _, mode := range []string{"square_left", "floating_center", "floating_offset"} {
		if _, err := apply(base, mode); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
			t.Fatalf("unsupported placement changed imported picture: %s, %v", mode, err)
		}
	}
	next, err := apply(base, "square_right")
	if err != nil {
		t.Fatal(err)
	}
	assertPlacement(next, "square_right")
	want := strings.NewReplacer(`<wp:align>left</wp:align>`, `<wp:align>right</wp:align>`, `wrapText="right"`, `wrapText="left"`).Replace(writer)
	if next.Revision != base.Revision+1 || string(s.pkg.document) != want {
		t.Fatal("square flip changed content outside the alignment or wrap side")
	}
	for _, part := range parts.parts {
		if part.header.Name != "word/document.xml" && !bytes.Equal(part.data, s.pkg.partData(part.header.Name, nil)) {
			t.Fatalf("unrelated package part changed: %s", part.header.Name)
		}
	}
	s, err = Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	assertPlacement(mustSnapshot(t, s), "square_right")
	historyRestore(t, s, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo did not restore the native file")
	}

	assertImportedPictureRestoresInline(t, s, filename)

	for name, raw := range map[string]string{
		"invalid crop":       strings.Replace(writer, `l="25000"`, `l="99500"`, 1),
		"opaque crop":        strings.Replace(writer, `l="25000"`, `custom="1" l="25000"`, 1),
		"both sides":         strings.Replace(writer, `wrapText="right"`, `wrapText="bothSides"`, 1),
		"page relative":      strings.Replace(writer, `relativeFrom="column"`, `relativeFrom="page"`, 1),
		"nonzero distance":   strings.Replace(writer, `distR="0"`, `distR="635"`, 1),
		"nonzero vertical":   strings.Replace(writer, `>635</wp:posOffset>`, `>1270</wp:posOffset>`, 1),
		"explicit break":     strings.Replace(writer, `<w:t>Following text`, `<w:br/><w:t>Following text`, 1),
		"complex following":  strings.Replace(writer, `<w:t>Following text`, `<w:fldChar w:fldCharType="begin"/><w:t>Following text`, 1),
		"active autoSpaceDE": strings.ReplaceAll(writer, `autoSpaceDE w:val="false"`, `autoSpaceDE w:val="true"`),
		"multiple columns":   strings.Replace(writer, `</w:body>`, `<w:sectPr><w:cols w:num="2"/></w:sectPr></w:body>`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			_, targets, _, err := inspect([]byte(raw), "imported", 1)
			if err != nil {
				t.Fatal(err)
			}
			for _, target := range targets {
				if target.importedPictureAlign != nil {
					t.Fatal("unsupported anchor exposed writable square alignment")
				}
			}
		})
	}
}

func assertImportedPictureRestoresInline(t *testing.T, session *Session, filename string) {
	t.Helper()
	initial := mustSnapshot(t, session)
	run := initial.Blocks[0].Paragraph.Runs[0]
	original := fileBytes(t, filename)
	before := session.pkg
	operation := Operation{Type: "update_image", TargetID: run.ID, Image: &ImageEdit{Action: "set_placement", Placement: "inline"}}
	input := ApplyInput{SessionID: initial.ID, BaseRevision: initial.Revision, Operations: []Operation{operation, operation}}
	if _, err := session.Apply(context.Background(), input, "ai"); err == nil ||
		!bytes.Equal(original, fileBytes(t, filename)) || mustSnapshot(t, session).Revision != initial.Revision {
		t.Fatal("imported picture inline conversion must reject batch placement changes")
	}
	input.Operations = []Operation{operation}
	saved, err := session.Apply(context.Background(), input, "ai")
	if err != nil {
		t.Fatal(err)
	}
	image := saved.Blocks[0].Paragraph.Runs[0].Picture
	if run.Picture.Crop != nil && (image == nil || image.Crop == nil || *image.Crop != *run.Picture.Crop) {
		t.Fatalf("conversion lost source crop: %+v", image)
	}
	if image == nil || !image.Preview || image.ImportedAnchor || image.RestoreInline ||
		image.WidthEMU != run.Picture.WidthEMU || image.HeightEMU != run.Picture.HeightEMU || image.Alt != run.Picture.Alt {
		t.Fatalf("conversion lost image details: %+v", image)
	}
	originalXML := string(before.document)
	start, finish := strings.Index(originalXML, "<wp:anchor"), strings.Index(originalXML, "</wp:anchor>")
	extent := strings.Index(originalXML, "<wp:extent")
	wrap := strings.Index(originalXML, "<wp:wrap")
	docPr := strings.Index(originalXML, "<wp:docPr")
	expected := originalXML[:start] + "<wp:inline>" + originalXML[extent:wrap] +
		originalXML[docPr:finish] + "</wp:inline>" + originalXML[finish+len("</wp:anchor>"):]
	if string(session.pkg.document) != expected || saved.Revision != initial.Revision+1 {
		t.Fatal("conversion changed something other than the known floating frame")
	}
	for _, part := range before.parts {
		if part.header.Name != "word/document.xml" && !bytes.Equal(part.data, session.pkg.partData(part.header.Name, nil)) {
			t.Fatalf("inline conversion changed unrelated part: %s", part.header.Name)
		}
	}
	if _, err := session.Apply(context.Background(), input, "ai"); err == nil {
		t.Fatal("stale anchor conversion unexpectedly succeeded")
	}
	reopened, err := Open(context.Background(), filename)
	if err != nil {
		t.Fatal(err)
	}
	if picture := mustSnapshot(t, reopened).Blocks[0].Paragraph.Runs[0].Picture; picture == nil || !picture.Preview || picture.ImportedAnchor {
		t.Fatal("inline conversion did not survive reopening")
	}
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo did not recover exact native anchor bytes")
	}
}

func assertRangeProtectsImportedInline(t *testing.T, filename, nativeXML string) {
	t.Helper()
	// Both range markers are outside the picture paragraph. Its original
	// offset editing remains available, but the inline conversion cannot
	// change the placement context of its bookmark.
	guarded := strings.Replace(nativeXML, "<w:body>", `<w:body><w:p><w:bookmarkStart w:id="1" w:name="ProtectedAnchor"/></w:p>`, 1)
	guarded = strings.Replace(guarded, "</w:body>", `<w:p><w:bookmarkEnd w:id="1"/></w:p></w:body>`, 1)
	rewritePackage(t, filename, func(name string, data []byte) []byte {
		if name == "word/document.xml" {
			return []byte(guarded)
		}
		return data
	}, nil)
	reopened, err := Open(context.Background(), filename)
	if err != nil {
		t.Fatal(err)
	}
	view := mustSnapshot(t, reopened)
	run := view.Blocks[1].Paragraph.Runs[0]
	if run.Picture == nil || !run.Picture.ImportedAnchor || run.Picture.RestoreInline {
		t.Fatalf("protected picture has the wrong conversion capability: %+v", run.Picture)
	}
	original := fileBytes(t, filename)
	operation := Operation{Type: "update_image", TargetID: run.ID, Image: &ImageEdit{Action: "set_placement", Placement: "inline"}}
	if _, err := reopened.Apply(context.Background(), ApplyInput{SessionID: view.ID, BaseRevision: view.Revision,
		Operations: []Operation{operation}}, "human"); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("conversion accepted a protected native picture")
	}
}
