package pptx

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"path/filepath"
	"testing"
)

func TestNativePictureAuthoringPreservesPackageAndReopens(t *testing.T) {
	for _, format := range []string{"png", "jpeg"} {
		t.Run(format, func(t *testing.T) {
			ctx := context.Background()
			target := filepath.Join(t.TempDir(), "picture.pptx")
			session, err := Create(ctx, target)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			var picture bytes.Buffer
			imageBytes := image.NewRGBA(image.Rect(0, 0, 40, 20))
			imageBytes.SetRGBA(0, 0, color.RGBA{R: 100, A: 255})
			if format == "png" {
				err = png.Encode(&picture, imageBytes)
			} else {
				err = jpeg.Encode(&picture, imageBytes, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			geometry := Geometry{X: 300, Y: 600, CX: 100000, CY: 100000}
			add := ObjectAddition{Kind: "picture", Name: "Native landscape", Geometry: geometry, Base64: base64.StdEncoding.EncodeToString(picture.Bytes())}
			apply := func(revision int, edit SlideObjectEdit) (Snapshot, error) {
				return session.Apply(ctx, revision, []Operation{{Slide: 1, Authoring: &edit}})
			}
			candidate := add
			candidate.Base64 = base64.StdEncoding.EncodeToString(picture.Bytes()[:picture.Len()/2])
			if _, err := apply(1, SlideObjectEdit{Add: &candidate}); err == nil {
				t.Fatal("truncated picture accepted")
			}
			deck, err := apply(1, SlideObjectEdit{Add: &add})
			if err != nil {
				t.Fatal(err)
			}
			last := len(deck.Slides[0].Objects) - 1
			pic := deck.Slides[0].Objects[last]
			if pic.Kind != "picture" || pic.Name != add.Name || !pic.AspectLocked ||
				pic.Authoring == nil || pic.Authoring.Kind != "picture" || !pic.Authoring.Delete ||
				pic.Geometry != (Geometry{X: 300, Y: 600, CX: 100000, CY: 50000}) {
				t.Fatalf("unexpected picture: %+v", pic)
			}
			savedBytes, err := session.Download(ctx, 2)
			if err != nil {
				t.Fatal(err)
			}
			reopened, err := Open(ctx, target)
			if err != nil {
				t.Fatal(err)
			}
			opened, err := reopened.Snapshot()
			reopened.Close()
			if err != nil || opened.Slides[0].Objects[last].ID != pic.ID {
				t.Fatalf("reopen lost picture: %+v, %v", opened, err)
			}
			original, slides, _, err := readPackage(starter)
			if err != nil {
				t.Fatal(err)
			}
			updated, _, _, err := readPackage(savedBytes)
			if err != nil {
				t.Fatal(err)
			}
			if len(updated.File) != len(original.File)+1 {
				t.Fatal("wrong number of picture package parts")
			}
			picPart := "ppt/slides/foloom-image-1." + format
			if media, err := readPart(entryByName(t, updated, picPart), maxPPTXPictureBytes); err != nil || !bytes.Equal(media, picture.Bytes()) {
				t.Fatal("picture bytes changed")
			}
			for _, part := range original.File {
				if part.Name != slides[0].name && part.Name != contentTypeFile && part.Name != partRelationshipsName(slides[0].name) &&
					!bytes.Equal(rawPart(t, part), rawPart(t, entryByName(t, updated, part.Name))) {
					t.Errorf("unrelated part changed: %s", part.Name)
				}
			}
			if _, err := apply(1, SlideObjectEdit{Delete: pic.ID}); err == nil {
				t.Fatal("stale revision mutation accepted")
			}
			if _, err := apply(2, SlideObjectEdit{Delete: pic.ID}); err != nil {
				t.Fatal(err)
			}
			deletedBytes, err := session.Download(ctx, 3)
			if err != nil {
				t.Fatal(err)
			}
			deleted, _, _, err := readPackage(deletedBytes)
			if err != nil {
				t.Fatal(err)
			}
			if len(deleted.File) != len(original.File) {
				t.Fatal("picture removal orphaned a part")
			}
			for _, part := range original.File {
				before, err := readPart(part, 8<<20)
				if err != nil {
					t.Fatal(err)
				}
				after, err := readPart(entryByName(t, deleted, part.Name), 8<<20)
				if err != nil || !bytes.Equal(before, after) {
					t.Errorf("part not restored by picture delete: %s", part.Name)
				}
			}
		})
	}
}
